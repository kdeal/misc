package forwardproxy

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestAccessFilesRejectFIFO(t *testing.T) {
	for _, field := range []string{"credentials", "destinations"} {
		t.Run(field, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "access")
			files := Files{Auth: path}
			contents := "alice:secret"
			if field == "destinations" {
				files = Files{AllowList: path}
				contents = `{"anonymous":{"example.com":{"ports":[443]}}}`
			}
			if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
				t.Fatal(err)
			}
			p, err := NewWithFiles(files)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			before := p.policy.Load()
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := unix.Mkfifo(path, 0600); err != nil {
				t.Fatal(err)
			}
			result := make(chan error, 2)
			go func() {
				result <- p.Reload()
				_, err := NewWithFiles(files)
				result <- err
			}()
			for _, operation := range []string{"reload", "startup"} {
				select {
				case err := <-result:
					if err == nil {
						t.Errorf("%s accepted a FIFO", operation)
					}
				case <-time.After(2 * time.Second):
					t.Fatalf("%s blocked on a FIFO", operation)
				}
			}
			if p.policy.Load() != before {
				t.Error("failed reload replaced previous policy")
			}
		})
	}
}
