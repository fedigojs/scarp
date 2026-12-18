//go:build windows

package terminal

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// conPTY is a program running in a Windows pseudo console (ConPTY, Windows 10 1809+). Its
// whole process tree lives in a job object, so closing the terminal can stop every program
// started in it, not only the shell.
type conPTY struct {
	hpc     windows.Handle
	in      *os.File // our end of the console's input
	out     *os.File // our end of the console's output
	process windows.Handle
	pid     int
	job     windows.Handle // 0 when the job could not be set up

	mu       sync.Mutex
	closed   bool
	exited   chan struct{}
	exitCode int

	outOnce sync.Once
	jobOnce sync.Once
}

var procUpdateProcThreadAttribute = windows.NewLazySystemDLL("kernel32.dll").NewProc("UpdateProcThreadAttribute")

// startPTY starts cmd attached to a new pseudo console of the given size.
func startPTY(cmd *exec.Cmd, cols, rows int) (ptyProcess, error) {
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, fmt.Errorf("create input pipe: %w", err)
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		_ = windows.CloseHandle(inR)
		_ = windows.CloseHandle(inW)
		return nil, fmt.Errorf("create output pipe: %w", err)
	}
	var hpc windows.Handle
	err := windows.CreatePseudoConsole(consoleSize(cols, rows), inR, outW, 0, &hpc)
	// The console keeps its own copies of these ends.
	_ = windows.CloseHandle(inR)
	_ = windows.CloseHandle(outW)
	if err != nil {
		_ = windows.CloseHandle(inW)
		_ = windows.CloseHandle(outR)
		return nil, fmt.Errorf("create pseudo console: %w", err)
	}
	p := &conPTY{
		hpc:    hpc,
		in:     os.NewFile(uintptr(inW), "conpty-in"),
		out:    os.NewFile(uintptr(outR), "conpty-out"),
		exited: make(chan struct{}),
	}
	if err := p.spawn(cmd); err != nil {
		// Older Windows versions block in ClosePseudoConsole until its output was read.
		go func() { _, _ = io.Copy(io.Discard, p.out); _ = p.out.Close() }()
		windows.ClosePseudoConsole(hpc)
		_ = p.in.Close()
		return nil, err
	}
	go p.waitExit()
	return p, nil
}

func (p *conPTY) spawn(cmd *exec.Cmd) error {
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return err
	}
	defer attrs.Delete()
	// The pseudo console handle itself is the attribute value (not a pointer to it), so call
	// the API directly instead of going through an unsafe.Pointer conversion.
	r, _, callErr := procUpdateProcThreadAttribute.Call(
		uintptr(unsafe.Pointer(attrs.List())), 0, //nolint:gosec // G103: Win32 call needs the raw attribute list pointer
		windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE,
		uintptr(p.hpc), unsafe.Sizeof(p.hpc), 0, 0)
	if r == 0 {
		return fmt.Errorf("attach pseudo console: %w", callErr)
	}

	si := new(windows.StartupInfoEx)
	si.Cb = uint32(unsafe.Sizeof(*si))
	// Without this the child can pick up Scarp's own standard handles instead of the console.
	si.Flags = windows.STARTF_USESTDHANDLES
	si.StdInput = windows.InvalidHandle
	si.StdOutput = windows.InvalidHandle
	si.StdErr = windows.InvalidHandle
	si.ProcThreadAttributeList = attrs.List()

	cmdLine := windows.ComposeCommandLine(cmd.Args)
	if cmd.SysProcAttr != nil && cmd.SysProcAttr.CmdLine != "" {
		cmdLine = cmd.SysProcAttr.CmdLine
	}
	app, err := windows.UTF16PtrFromString(cmd.Path)
	if err != nil {
		return err
	}
	line, err := windows.UTF16PtrFromString(cmdLine)
	if err != nil {
		return err
	}
	var dir *uint16
	if cmd.Dir != "" {
		if dir, err = windows.UTF16PtrFromString(cmd.Dir); err != nil {
			return err
		}
	}
	envList := cmd.Env
	if envList == nil {
		envList = os.Environ()
	}
	env, err := environmentBlock(envList)
	if err != nil {
		return err
	}

	var pi windows.ProcessInformation
	flags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_SUSPENDED)
	if err := windows.CreateProcess(app, line, nil, nil, false, flags, &env[0], dir, &si.StartupInfo, &pi); err != nil {
		return fmt.Errorf("start %s: %w", cmd.Path, err)
	}
	p.process = pi.Process
	p.pid = int(pi.ProcessId)
	// Put the program into the job before it runs, so every child it starts lands there too.
	p.job = newKillOnCloseJob(pi.Process)
	_, _ = windows.ResumeThread(pi.Thread)
	_ = windows.CloseHandle(pi.Thread)
	return nil
}

// newKillOnCloseJob puts process into a new job whose processes all die when the job handle is
// closed (also when Scarp itself exits or crashes). Returns 0 when that is not possible; the
// terminal then works, it just can't stop leftover child processes.
func newKillOnCloseJob(process windows.Handle) windows.Handle {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil { //nolint:gosec // G103: Win32 struct by pointer
		_ = windows.CloseHandle(job)
		return 0
	}
	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		_ = windows.CloseHandle(job)
		return 0
	}
	return job
}

func (p *conPTY) waitExit() {
	_, _ = windows.WaitForSingleObject(p.process, windows.INFINITE)
	var code uint32
	if err := windows.GetExitCodeProcess(p.process, &code); err != nil {
		p.exitCode = -1
	} else {
		p.exitCode = int(code)
	}
	_ = windows.CloseHandle(p.process)
	close(p.exited)
	// Like a hangup on Unix: what the shell left running goes with it.
	p.killJob()
	// The console keeps its output pipe open after its last program exits; closing the console
	// is what ends the output with EOF.
	_ = p.Close()
}

// killJob ends every process left in the session's job and waits until they are gone:
// TerminateJobObject only starts that, and a process that still runs keeps its working folder
// locked (it can't be deleted or renamed, e.g. right after closing a project).
func (p *conPTY) killJob() {
	p.jobOnce.Do(func() {
		if p.job == 0 {
			return
		}
		// The job's process counter drops a moment before a process has fully exited (its
		// handle signalled, its open files and working folder released), so wait on the
		// processes themselves, then on the counter for any started after the list was read.
		procs := openJobProcesses(p.job)
		_ = windows.TerminateJobObject(p.job, 1)
		deadline := time.Now().Add(5 * time.Second)
		for _, h := range procs {
			if left := time.Until(deadline); left > 0 {
				_, _ = windows.WaitForSingleObject(h, uint32(left.Milliseconds())) //nolint:gosec // G115: at most 5000
			}
			_ = windows.CloseHandle(h)
		}
		for jobActiveProcesses(p.job) > 0 && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		_ = windows.CloseHandle(p.job)
	})
}

// jobProcessIDs is JOBOBJECT_BASIC_PROCESS_ID_LIST with room for a terminal's worth of processes.
type jobProcessIDs struct {
	Assigned uint32
	Listed   uint32
	IDs      [256]uintptr
}

// openJobProcesses opens a handle to wait on for each process in job. With more processes than
// fit, Windows fills the list and reports ERROR_MORE_DATA; the rest are waited for by count.
func openJobProcesses(job windows.Handle) []windows.Handle {
	var list jobProcessIDs
	err := windows.QueryInformationJobObject(job, windows.JobObjectBasicProcessIdList,
		uintptr(unsafe.Pointer(&list)), uint32(unsafe.Sizeof(list)), nil) //nolint:gosec // G103: Win32 struct by pointer
	if err != nil && !errors.Is(err, windows.ERROR_MORE_DATA) {
		return nil
	}
	n := min(int(list.Listed), len(list.IDs))
	out := make([]windows.Handle, 0, n)
	for _, id := range list.IDs[:n] {
		if h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(id)); err == nil { //nolint:gosec // G115: process ids fit in a DWORD
			out = append(out, h)
		}
	}
	return out
}

// jobAccounting is JOBOBJECT_BASIC_ACCOUNTING_INFORMATION.
type jobAccounting struct {
	TotalUserTime             int64
	TotalKernelTime           int64
	ThisPeriodTotalUserTime   int64
	ThisPeriodTotalKernelTime int64
	TotalPageFaultCount       uint32
	TotalProcesses            uint32
	ActiveProcesses           uint32
	TotalTerminatedProcesses  uint32
}

// jobActiveProcesses returns how many processes still run in job (0 when it can't be read).
func jobActiveProcesses(job windows.Handle) uint32 {
	var info jobAccounting
	err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil) //nolint:gosec // G103: Win32 struct by pointer
	if err != nil {
		return 0
	}
	return info.ActiveProcesses
}

func (p *conPTY) Read(b []byte) (int, error) {
	n, err := p.out.Read(b)
	if err != nil {
		p.outOnce.Do(func() { _ = p.out.Close() })
	}
	return n, err
}

func (p *conPTY) Write(b []byte) (int, error) { return p.in.Write(b) }

func (p *conPTY) Pid() int { return p.pid }

// Close closes the console: its programs get a console close event (Windows ends them a few
// seconds later if they ignore it). It does not block; the output ends with EOF once the
// console is gone.
func (p *conPTY) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	p.mu.Unlock()
	// Older Windows versions block in ClosePseudoConsole until the output has been read,
	// so never do it on the caller's goroutine.
	go func() {
		windows.ClosePseudoConsole(p.hpc)
		_ = p.in.Close()
	}()
	return nil
}

func (p *conPTY) Resize(cols, rows int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	return windows.ResizePseudoConsole(p.hpc, consoleSize(cols, rows))
}

func (p *conPTY) Wait() int {
	<-p.exited
	return p.exitCode
}

func (p *conPTY) snapshot() processTree { return processTree{p: p} }

func consoleSize(cols, rows int) windows.Coord {
	clamp := func(v int) int16 {
		if v < 1 {
			return 1
		}
		if v > 32767 {
			return 32767
		}
		return int16(v)
	}
	return windows.Coord{X: clamp(cols), Y: clamp(rows)}
}

// environmentBlock builds a CreateProcess environment block from KEY=value entries. Later
// entries win and keys compare case-insensitively (Path and PATH are the same variable), as
// exec.Cmd does.
func environmentBlock(env []string) ([]uint16, error) {
	index := map[string]int{}
	var kept []string
	for _, kv := range env {
		start := 0
		if strings.HasPrefix(kv, "=") { // per-drive variables like "=C:=C:\\dir"
			start = 1
		}
		eq := strings.IndexByte(kv[start:], '=')
		if eq < 0 || strings.ContainsRune(kv, 0) {
			continue
		}
		key := strings.ToUpper(kv[:start+eq])
		if i, ok := index[key]; ok {
			kept[i] = kv
			continue
		}
		index[key] = len(kept)
		kept = append(kept, kv)
	}
	if _, ok := index["SYSTEMROOT"]; !ok {
		if v := os.Getenv("SYSTEMROOT"); v != "" {
			kept = append(kept, "SYSTEMROOT="+v)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool { return strings.ToUpper(kept[i]) < strings.ToUpper(kept[j]) })
	var block []uint16
	for _, kv := range kept {
		u, err := windows.UTF16FromString(kv)
		if err != nil {
			return nil, err
		}
		block = append(block, u...) // includes the terminating NUL
	}
	return append(block, 0), nil
}

// childProcessNames returns the executable names of every process below root, except the
// console host that ConPTY starts for the session.
func childProcessNames(root int) ([]string, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseHandle(snap) }()
	type proc struct {
		pid, ppid uint32
		name      string
	}
	var all []proc
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		all = append(all, proc{e.ProcessID, e.ParentProcessID, windows.UTF16ToString(e.ExeFile[:])})
	}
	children := map[uint32][]proc{}
	for _, p := range all {
		if p.pid != p.ppid {
			children[p.ppid] = append(children[p.ppid], p)
		}
	}
	var names []string
	if root <= 0 {
		return nil, nil
	}
	rootPid := uint32(root) //nolint:gosec // checked positive; Windows pids are DWORDs
	seen := map[uint32]bool{rootPid: true}
	queue := []uint32{rootPid}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		for _, c := range children[pid] {
			if seen[c.pid] {
				continue
			}
			seen[c.pid] = true
			queue = append(queue, c.pid)
			switch strings.ToLower(c.name) {
			case "conhost.exe", "openconsole.exe":
				continue
			}
			name := c.name
			if strings.HasSuffix(strings.ToLower(name), ".exe") {
				name = name[:len(name)-4]
			}
			names = append(names, name)
		}
	}
	return names, nil
}

// waitExited waits up to d for the program to exit.
func (p *conPTY) waitExited(d time.Duration) bool {
	select {
	case <-p.exited:
		return true
	case <-time.After(d):
		return false
	}
}
