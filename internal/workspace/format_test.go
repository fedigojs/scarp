package workspace

import (
	"strings"
	"testing"
)

func TestFormatContentJSONAndGo(t *testing.T) {
	svc := NewService(nil)
	defer svc.Close()

	res, err := svc.FormatContent("", "config.json", "json", `{"b":2,"a":[1,2]}`)
	if err != nil {
		t.Fatalf("format json failed: %v", err)
	}
	if !res.Changed || !strings.Contains(res.Content, "\n  \"b\": 2") {
		t.Fatalf("unexpected formatted json: %+v", res)
	}

	goRes, err := svc.FormatContent("", "main.go", "go", "package main\nfunc main(){println(1)}\n")
	if err != nil {
		t.Fatalf("format go failed: %v", err)
	}
	if !goRes.Changed || !strings.Contains(goRes.Content, "func main() {") {
		t.Fatalf("unexpected formatted go: %+v", goRes)
	}
}
