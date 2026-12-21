package httpserver

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/graeme-lockley/ai-harness/api"
)

func TestReadTail_StatFails(t *testing.T) {
	old := statFile
	statFile = func(*os.File) (os.FileInfo, error) { return nil, errors.New("stale handle") }
	t.Cleanup(func() { statFile = old })
	path := filepath.Join(t.TempDir(), "r1.log")
	os.WriteFile(path, []byte("x"), 0o644)
	if err := readTail(path, 10, &api.RunLogRead{}); err == nil || err.Error() != "stale handle" {
		t.Errorf("err = %v", err)
	}
}
