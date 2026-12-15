package runconfig

import "testing"

func TestBusyPort(t *testing.T) {
	cases := []struct {
		name, out string
		want      int
	}{
		{"go any", "2026/12/15 listen tcp :8080: bind: address already in use\nexit status 1", 8080},
		{"go host", "Error: listen tcp 127.0.0.1:9000: bind: address already in use", 9000},
		{"go ipv6", "listen tcp [::1]:6060: bind: address already in use", 6060},
		{"node ipv6", "Error: listen EADDRINUSE: address already in use :::3000\n    at Server.setupListenHandle", 3000},
		{"node ipv4", "Error: listen EADDRINUSE: address already in use 127.0.0.1:5173", 5173},
		{"node error object", "  code: 'EADDRINUSE',\n  errno: -48,\n  syscall: 'listen',\n  address: '::',\n  port: 4000\n", 0},
		{"python uvicorn", "ERROR:    [Errno 48] error while attempting to bind on address ('127.0.0.1', 8000): address already in use", 8000},
		{"python plain", "OSError: [Errno 98] Address already in use", 0},
		{"flask", "Address already in use\nPort 5000 is in use by another program.", 5000},
		{"spring", "Web server failed to start. Port 8080 was already in use.", 8080},
		{"vite strict", "error when starting dev server:\nError: Port 5173 is already in use", 5173},
		{"puma", "Address already in use - bind(2) for \"0.0.0.0\" port 3000 (Errno::EADDRINUSE)", 3000},
		{"docker allocated", "Error response from daemon: driver failed programming external connectivity on endpoint web: Bind for 0.0.0.0:8080 failed: port is already allocated", 8080},
		{"docker desktop", "Error response from daemon: Ports are not available: exposing port TCP 0.0.0.0:5432 -> 0.0.0.0:0: listen tcp 0.0.0.0:5432: bind: address already in use", 5432},
		{"docker bind host", "failed to bind host port for 0.0.0.0:6379:172.17.0.2:6379/tcp: address already in use", 6379},
		{"colored", "\x1b[31mError: listen EADDRINUSE: address already in use :::3001\x1b[0m", 3001},
		{"last error wins", "listen tcp :8080: bind: address already in use\nretrying on 8081\nlisten tcp :8081: bind: address already in use", 8081},
		{"out of range", "listen tcp :99999: bind: address already in use", 0},
		{"unrelated numbers", "Server started in 3000ms", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := BusyPort(c.out); got != c.want {
				t.Fatalf("got %d, want %d", got, c.want)
			}
		})
	}
}

func TestExplainPortInUse(t *testing.T) {
	c := RunConfig{Name: "web", Command: "npm run dev"}
	h := Explain(c, "Error: listen EADDRINUSE: address already in use :::3000\n")
	if h == nil || h.Action != "port-in-use" || h.Port != 3000 {
		t.Fatalf("got %+v", h)
	}
	// No port in the message: the plain hint, with no button that would need one.
	h = Explain(c, "OSError: [Errno 48] Address already in use\n")
	if h == nil || h.Action != "" || h.Port != 0 {
		t.Fatalf("got %+v", h)
	}
	h = Explain(c, "docker: Error response from daemon: Bind for 0.0.0.0:8080 failed: port is already allocated.\n")
	if h == nil || h.Port != 8080 {
		t.Fatalf("docker: %+v", h)
	}
}
