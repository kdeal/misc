package deploy

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

var shaPattern = regexp.MustCompile("^[0-9a-f]{40}$")
var repoPattern = regexp.MustCompile("^[a-zA-Z0-9-]+/[a-zA-Z0-9_][a-zA-Z0-9_.-]*$")

type Config struct {
	Repo, Source, State string
}

// Run parses the shared flags and handles process signals.
func (c *Config) Run(start func(context.Context) error) error {
	flag.StringVar(&c.Repo, "repo", "", "GitHub owner/name")
	flag.StringVar(&c.Source, "source", "", "relative directory within repository")
	flag.StringVar(&c.State, "state", "/var/lib/k3s-deploy", "shared state directory")
	flag.Parse()
	if flag.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if !repoPattern.MatchString(c.Repo) || !filepath.IsLocal(c.Source) || filepath.Clean(c.Source) != c.Source || c.Source == "." || strings.ContainsAny(c.Source, "\n\r") {
		return errors.New("provide -repo owner/name and a clean relative -source subdirectory")
	}
	if !filepath.IsAbs(c.State) {
		return errors.New("-state must be absolute")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return start(ctx)
}

func ValidSHA(s string) bool { return shaPattern.MatchString(s) }

func (c Config) File(name string) string { return filepath.Join(c.State, name) }

// The web user can edit this one pre-created inode but cannot replace it.
// Both processes lock it before reading or changing its contents.
func (c Config) LockDesired(write bool) (*os.File, error) {
	flags, lock := os.O_RDONLY, unix.LOCK_SH
	if write {
		flags, lock = os.O_RDWR, unix.LOCK_EX
	}
	f, err := os.OpenFile(c.File("desired"), flags|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	if err = unix.Flock(int(f.Fd()), lock|unix.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func (c Config) Desired() (string, time.Time, error) {
	f, err := c.LockDesired(false)
	if err != nil {
		return "", time.Time{}, err
	}
	defer f.Close()
	return ReadDesired(f)
}

func WriteDesired(f *os.File, sha string) error {
	if !shaPattern.MatchString(sha) {
		return errors.New("invalid SHA")
	}
	if _, err := f.WriteAt([]byte(sha+"\n"), 0); err != nil {
		return err
	}
	if err := f.Truncate(41); err != nil {
		return err
	}
	return f.Sync()
}

func ReadDesired(f *os.File) (string, time.Time, error) {
	info, err := f.Stat()
	if err != nil {
		return "", time.Time{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > 42 {
		return "", info.ModTime(), errors.New("desired must be a short regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, 43))
	sha := strings.TrimSpace(string(b))
	if sha != "" && !shaPattern.MatchString(sha) {
		return "", info.ModTime(), errors.New("expected a full lowercase commit SHA")
	}
	return sha, info.ModTime(), err
}

func (c Config) Applied() (string, error) {
	b, err := os.ReadFile(c.File("applied"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	s := strings.TrimSpace(string(b))
	if !shaPattern.MatchString(s) {
		return "", errors.New("invalid applied file")
	}
	return s, nil
}
