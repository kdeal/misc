package forwardproxy

import (
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestAccessFilesRejectFIFO(t *testing.T) {
	path := allowListFile(t, "{}")
	p := testProxy(t, Config{AllowList: path})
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
		_, err := loadAllowList(path)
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
}
