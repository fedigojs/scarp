package terminal

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"scarp/internal/applog"
	"scarp/internal/fsutil"
)

// Shell integration: an interactive zsh or bash terminal loads a small script that marks where
// each prompt, command and command output starts, and how the command ended, with OSC 133
// sequences ("semantic prompt" marks):
//
//	ESC ] 133 ; A BEL                         prompt starts
//	ESC ] 133 ; B BEL                         prompt ends, the command line starts (bash only)
//	ESC ] 133 ; C ; cmdline_url=<text> BEL     the command runs, its output starts
//	ESC ] 133 ; D ; <exit code> BEL           the command finished
//
// <text> is the command line with %, ;, and control characters percent-encoded. The terminal
// view turns these marks into command blocks (copy a command's output, jump between commands).
//
// The user's own startup files are never changed: zsh gets a ZDOTDIR with a .zshenv that puts
// the user's ZDOTDIR back and loads their .zshenv; bash gets an --rcfile that loads the same
// files a login shell would. The hooks are added after the user's own setup.

// zshEnv is the .zshenv in the integration ZDOTDIR. zsh reads it first; after it ZDOTDIR is the
// user's again, so zsh reads the user's .zprofile, .zshrc and .zlogin as usual.
const zshEnv = `# Scarp shell integration (generated, safe to delete).
if [[ -n "${SCARP_USER_ZDOTDIR+x}" ]]; then
  ZDOTDIR="$SCARP_USER_ZDOTDIR"
else
  unset ZDOTDIR
fi
unset SCARP_USER_ZDOTDIR
if [[ -r "${ZDOTDIR:-$HOME}/.zshenv" ]]; then
  builtin source "${ZDOTDIR:-$HOME}/.zshenv"
fi
if [[ -o interactive && -z "${_scarp_integration_loaded-}" ]]; then
  _scarp_integration_loaded=1
  _scarp_osc_text() {
    local s=$1
    s=${s//\%/%25}
    s=${s//;/%3B}
    s=${s//$'\n'/%0A}
    s=${s//$'\r'/%0D}
    s=${s//$'\t'/%09}
    s=${s//$'\e'/%1B}
    s=${s//$'\a'/%07}
    REPLY=$s
  }
  _scarp_precmd() {
    local ret=$?
    if [[ -n "${_scarp_running-}" ]]; then
      builtin printf '\033]133;D;%s\007' "$ret"
      _scarp_running=
    fi
    builtin printf '\033]133;A\007'
    return $ret
  }
  _scarp_preexec() {
    _scarp_running=1
    _scarp_osc_text "$1"
    builtin printf '\033]133;C;cmdline_url=%s\007' "$REPLY"
  }
  # The hooks go in right before the first prompt, after .zshrc and .zlogin: frameworks that
  # rebuild precmd_functions in .zshrc can't drop them, and _scarp_precmd runs first, so it
  # sees the command's exit status.
  _scarp_install() {
    precmd_functions=(${precmd_functions:#_scarp_install})
    precmd_functions=(_scarp_precmd ${precmd_functions:#_scarp_precmd})
    preexec_functions=(${preexec_functions:#_scarp_preexec} _scarp_preexec)
    builtin printf '\033]133;A\007'
  }
  typeset -ga precmd_functions preexec_functions
  precmd_functions+=(_scarp_install)
fi
`

// bashRC is the --rcfile for bash. Bash started with --rcfile is not a login shell, so the
// script loads the files a login shell reads (/etc/profile, then the first of ~/.bash_profile,
// ~/.bash_login, ~/.profile), which usually load ~/.bashrc themselves.
const bashRC = `# Scarp shell integration (generated, safe to delete).
if [[ -n "${SCARP_BASH_LOGIN-}" ]]; then
  unset SCARP_BASH_LOGIN
  [[ -r /etc/profile ]] && builtin source /etc/profile
  for _scarp_f in "$HOME/.bash_profile" "$HOME/.bash_login" "$HOME/.profile"; do
    if [[ -r "$_scarp_f" ]]; then
      builtin source "$_scarp_f"
      break
    fi
  done
  unset _scarp_f
else
  [[ -r "$HOME/.bashrc" ]] && builtin source "$HOME/.bashrc"
fi

if [[ -z "${_scarp_integration_loaded-}" ]]; then
  _scarp_integration_loaded=1
  _scarp_running=
  _scarp_at_prompt=
  _scarp_hist=

  _scarp_osc_text() {
    local s=$1
    s=${s//\%/%25}
    s=${s//;/%3B}
    s=${s//$'\n'/%0A}
    s=${s//$'\r'/%0D}
    s=${s//$'\t'/%09}
    s=${s//$'\e'/%1B}
    s=${s//$'\a'/%07}
    REPLY=$s
  }
  _scarp_prompt_start() {
    local ret=$?
    _scarp_at_prompt=
    if [[ -n "$_scarp_running" ]]; then
      builtin printf '\033]133;D;%s\007' "$ret"
      _scarp_running=
    fi
    return $ret
  }
  _scarp_prompt_end() {
    local ret=$?
    builtin printf '\033]133;A\007'
    case "$PS1" in
      *'133;B'*) ;;
      *) PS1="$PS1"'\[\033]133;B\007\]' ;;
    esac
    _scarp_hist=$(HISTTIMEFORMAT= builtin history 1)
    _scarp_at_prompt=1
    return $ret
  }
  # DEBUG runs before every simple command; the first one after a prompt is where the user's
  # command line starts running.
  _scarp_debug() {
    [[ -n "$_scarp_at_prompt" ]] || return 0
    case "$BASH_COMMAND" in
      _scarp_prompt_start*|_scarp_prompt_end*) return 0 ;;
    esac
    _scarp_at_prompt=
    _scarp_running=1
    local h
    h=$(HISTTIMEFORMAT= builtin history 1)
    if [[ -n "$h" && "$h" != "$_scarp_hist" ]]; then
      h="${h#"${h%%[![:space:]]*}"}"
      h="${h#"${h%%[![:digit:]]*}"}"
      h="${h#"${h%%[![:space:]]*}"}"
      _scarp_osc_text "$h"
      builtin printf '\033]133;C;cmdline_url=%s\007' "$REPLY"
    else
      # Not in history (HISTCONTROL=ignorespace...): the view reads it from the screen.
      builtin printf '\033]133;C\007'
    fi
  }

  if [[ -z "$(builtin trap -p DEBUG)" ]]; then
    builtin trap '_scarp_debug' DEBUG
  fi
  if [[ "$(builtin declare -p PROMPT_COMMAND 2>/dev/null)" == "declare -a"* ]]; then
    PROMPT_COMMAND=(_scarp_prompt_start "${PROMPT_COMMAND[@]}" _scarp_prompt_end)
  else
    PROMPT_COMMAND="_scarp_prompt_start${PROMPT_COMMAND:+; $PROMPT_COMMAND}; _scarp_prompt_end"
  fi
fi
`

// SetCommandBlocks sets where s reads whether new shell terminals load the integration script
// (Settings > Terminal > Command blocks). A plain function so Wails doesn't bind it.
func SetCommandBlocks(s *Service, enabled func() bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blocksPref = enabled
}

func (s *Service) commandBlocksEnabled() bool {
	s.mu.Lock()
	pref := s.blocksPref
	s.mu.Unlock()
	return pref == nil || pref()
}

// integrationFiles returns a private folder with the integration scripts, writing them when
// they are missing. They are checked every time: if the folder were gone (a temp cleaner, app
// shutdown), zsh would start with a ZDOTDIR that has no files and skip the user's own setup.
func (s *Service) integrationFiles() (string, error) {
	s.integMu.Lock()
	defer s.integMu.Unlock()
	if s.integDir != "" && integrationFilesIntact(s.integDir) {
		return s.integDir, nil
	}
	if s.integDir != "" {
		_ = os.RemoveAll(s.integDir)
		s.integDir = ""
	}
	dir, err := os.MkdirTemp("", "scarp-shell-")
	if err != nil {
		return "", err
	}
	if err := writeIntegrationFiles(dir); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	s.integDir = dir
	return dir, nil
}

func integrationFilesIntact(dir string) bool {
	for name, want := range map[string]string{
		filepath.Join(dir, "zsh", ".zshenv"): zshEnv,
		filepath.Join(dir, "bashrc"):         bashRC,
	} {
		if b, err := os.ReadFile(name); err != nil || string(b) != want {
			return false
		}
	}
	return true
}

func writeIntegrationFiles(dir string) error {
	zdot := filepath.Join(dir, "zsh")
	if err := os.MkdirAll(zdot, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(zdot, ".zshenv"), []byte(zshEnv), 0o600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "bashrc"), []byte(bashRC), 0o600)
}

// removeIntegrationFiles deletes the scripts folder (app shutdown). Running shells read their
// startup files when they start, so they don't need it any more.
func (s *Service) removeIntegrationFiles() {
	s.integMu.Lock()
	defer s.integMu.Unlock()
	if s.integDir != "" {
		_ = os.RemoveAll(s.integDir)
		s.integDir = ""
	}
}

// addShellIntegration makes cmd (an interactive shell from shellCommand(shell, "")) load the
// integration script. Shells other than zsh and bash, and Windows, are left alone.
func (s *Service) addShellIntegration(shell string, cmd *exec.Cmd) {
	if runtime.GOOS == "windows" || !s.commandBlocksEnabled() {
		return
	}
	kind := shellKind(shell)
	if kind != "zsh" && kind != "bash" {
		return
	}
	dir, err := s.integrationFiles()
	if err != nil {
		applog.Warn("term", "shell integration unavailable", "err", err)
		return
	}
	cmd.Env = integrationEnv(kind, dir, cmd.Env)
	if kind == "bash" {
		// "-l" and --rcfile don't mix: a login bash ignores --rcfile.
		cmd.Args = []string{cmd.Args[0], "--rcfile", filepath.Join(dir, "bashrc"), "-i"}
	}
}

// integrationEnv returns env with the variables the integration scripts need. Later entries
// win over earlier ones in exec.Cmd.Env.
func integrationEnv(kind, dir string, env []string) []string {
	switch kind {
	case "zsh":
		if v, ok := lookupEnv(env, "ZDOTDIR"); ok {
			env = append(env, "SCARP_USER_ZDOTDIR="+v)
		}
		return append(env, "ZDOTDIR="+filepath.Join(dir, "zsh"))
	case "bash":
		return append(env, "SCARP_BASH_LOGIN=1")
	}
	return env
}

func lookupEnv(env []string, key string) (string, bool) {
	val, found := "", false
	prefix := key + "="
	for _, kv := range env {
		if len(kv) >= len(prefix) && kv[:len(prefix)] == prefix {
			val, found = kv[len(prefix):], true
		}
	}
	return val, found
}

// SaveOutput writes text (a command's output from the terminal view) to dest, a file the user
// picked in a Save dialog.
func (s *Service) SaveOutput(dest, text string) error {
	if dest == "" {
		return fmt.Errorf("no file chosen")
	}
	return fsutil.WriteFileAtomic(dest, []byte(text), 0o644)
}
