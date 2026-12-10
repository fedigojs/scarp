package lsp

import "testing"

func TestFallbackOutlineGoAndPython(t *testing.T) {
	goSrc := `package demo

type Server struct{}

func NewServer() *Server { return nil }
func (s *Server) Start() error { return nil }
`
	goSyms := fallbackOutline("go", goSrc)
	if len(goSyms) != 3 {
		t.Fatalf("expected 3 go symbols, got %+v", goSyms)
	}
	if goSyms[0].Name != "Server" || goSyms[0].Kind != "type" ||
		goSyms[1].Name != "NewServer" || goSyms[1].Kind != "function" ||
		goSyms[2].Name != "Start" || goSyms[2].Kind != "method" {
		t.Fatalf("unexpected go outline: %+v", goSyms)
	}

	pySrc := `class Account:
    def balance(self):
        return 0

async def sync_all():
    pass
`
	pySyms := fallbackOutline("python", pySrc)
	if len(pySyms) != 3 || pySyms[0].Kind != "class" || pySyms[1].Kind != "method" || pySyms[2].Kind != "function" {
		t.Fatalf("unexpected python outline: %+v", pySyms)
	}
}
