package secretstore

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/runnelhq/runnel/internal/paths"
)

// The helper process of the tests below: the test binary started again with
// helperEnv set does the work of one process and exits.
const helperEnv = "RUNNEL_SECRETSTORE_TEST_HELPER"

func TestHelperProcess(t *testing.T) {
	mode := os.Getenv(helperEnv)
	if mode == "" {
		t.Skip("helper process of other tests")
	}
	dir, arg := os.Getenv("HELPER_DIR"), os.Getenv("HELPER_ARG")
	if err := helper(mode, dir, arg); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

func helper(mode, dir, arg string) error {
	switch mode {
	case "set": // arg: project; sets p<pid>-0 … p<pid>-9 and deletes old-<pid>
		s := &Store{Dir: dir}
		prefix := "p" + strconv.Itoa(os.Getpid())
		for i := range 10 {
			name := prefix + "-" + strconv.Itoa(i)
			if err := s.Set(arg, name, "value of "+name, now); err != nil {
				return err
			}
		}
		_, err := s.Delete(arg, "old-"+os.Getenv("HELPER_ID"))
		return err
	case "create": // arg: key file; prints what createOnce returned
		data, err := createOnce(arg, randomContent)
		if err == nil {
			_, err = fmt.Print(hex.EncodeToString(data))
		}
		return err
	}
	return fmt.Errorf("unknown mode %q", mode)
}

func randomContent() ([]byte, error) {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	time.Sleep(5 * time.Millisecond) // widen the window of the race
	return b, err
}

// startHelpers starts n helper processes at once and returns their output.
func startHelpers(t *testing.T, n int, mode, dir, arg string) []string {
	t.Helper()
	cmds := make([]*exec.Cmd, n)
	outs := make([]*bytes.Buffer, n)
	for i := range cmds {
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$") //nolint:gosec // the test binary itself
		cmd.Env = append(os.Environ(), helperEnv+"="+mode, "HELPER_DIR="+dir, "HELPER_ARG="+arg, "HELPER_ID="+strconv.Itoa(i))
		outs[i] = &bytes.Buffer{}
		cmd.Stdout = outs[i]
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds[i] = cmd
		t.Cleanup(func() {
			if t.Failed() && stderr.Len() > 0 {
				t.Logf("helper %d: %s", i, stderr.String())
			}
		})
	}
	res := make([]string, n)
	for i, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Errorf("helper %d: %v", i, err)
		}
		res[i] = outs[i].String()
	}
	return res
}

// Changes from several processes at once all arrive (K18): before the lock, the last
// write won and the others were lost.
func TestConcurrentSetProcesses(t *testing.T) {
	s, project := newStore(t)
	const n = 4
	for i := range n {
		if err := s.Set(project, "old-"+strconv.Itoa(i), "x", now); err != nil {
			t.Fatal(err)
		}
	}
	startHelpers(t, n, "set", s.Dir, project)
	list, err := s.List(project)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != n*10 {
		t.Fatalf("%d secrets, want %d: %v", len(list), n*10, list)
	}
	for _, info := range list {
		if v, ok, err := s.Get(project, info.Name); err != nil || !ok || v != "value of "+info.Name {
			t.Errorf("%s: %q %v %v", info.Name, v, ok, err)
		}
	}
}

func TestConcurrentSetGoroutines(t *testing.T) {
	s, project := newStore(t)
	// On a slow disk, the changes together take longer than one may wait for the lock
	// (TestLockTimeout); here only matters that none is lost.
	old := lockWait
	lockWait = time.Minute
	defer func() { lockWait = old }()
	const n = 20
	var wg sync.WaitGroup
	errs := make(chan error, n*6)
	for g := range n {
		wg.Go(func() {
			for i := range 5 {
				name := fmt.Sprintf("g%d-%d", g, i)
				errs <- s.Set(project, name, "value of "+name, now)
			}
			if g%2 == 0 { // deletes run alongside the sets
				_, err := s.Delete(project, fmt.Sprintf("g%d-0", g))
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.List(project)
	if err != nil || len(list) != n*5-n/2 {
		t.Fatalf("%d secrets, want %d: %v", len(list), n*5-n/2, err)
	}
	for _, info := range list {
		if v, ok, err := s.Get(project, info.Name); err != nil || !ok || v != "value of "+info.Name {
			t.Errorf("%s: %q %v %v", info.Name, v, ok, err)
		}
	}
}

// A change waits for the lock up to lockWait, then reports that the store is busy; the
// lock is released after errors, too.
func TestLockTimeout(t *testing.T) {
	s, project := newStore(t)
	old := lockWait
	lockWait = 200 * time.Millisecond
	t.Cleanup(func() { lockWait = old })
	if err := s.Set(project, "a", "1", now); err != nil {
		t.Fatal(err)
	}
	key, _ := paths.ProjectKey(project)
	unlock, err := lock(s.path(key) + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := s.Set(project, "b", "2", now); !errors.Is(err, ErrBusy) {
		t.Fatalf("set while locked: %v", err)
	}
	if d := time.Since(start); d < lockWait {
		t.Errorf("gave up after %v", d)
	}
	if _, err := s.Delete(project, "a"); !errors.Is(err, ErrBusy) {
		t.Fatalf("delete while locked: %v", err)
	}
	// Reading needs no lock.
	if v, ok, err := s.Get(project, "a"); err != nil || !ok || v != "1" {
		t.Fatalf("get while locked: %q %v %v", v, ok, err)
	}
	// Waiting ends when the lock is released.
	time.AfterFunc(50*time.Millisecond, unlock)
	if err := s.Set(project, "b", "2", now); err != nil {
		t.Fatalf("set after unlock: %v", err)
	}
	// An error inside the lock releases it.
	t.Setenv(MasterKeyEnv, base64.StdEncoding.EncodeToString([]byte("another key of 32 bytes ........")))
	if err := s.Set(project, "c", "3", now); !errors.Is(err, ErrOtherKey) {
		t.Fatalf("other key: %v", err)
	}
	t.Setenv(MasterKeyEnv, testKey)
	if ok, err := s.Delete(project, "b"); !ok || err != nil {
		t.Fatalf("delete after an error: %v %v", ok, err)
	}
	// Deleting what is not set makes no folder.
	empty := &Store{Dir: filepath.Join(t.TempDir(), "none")}
	if ok, err := empty.Delete(project, "a"); ok || err != nil {
		t.Fatalf("delete in an empty store: %v %v", ok, err)
	}
	if _, err := os.Stat(empty.Dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("delete made the folder: %v", err)
	}
}

// Processes that create the key file at once all end with the same key, the one in the
// file (two keys would make the values of one of them unreadable).
func TestCreateOnceProcesses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets", keyFile)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	outs := startHelpers(t, 6, "create", filepath.Dir(path), path)
	data, err := os.ReadFile(path) //nolint:gosec // test file
	if err != nil {
		t.Fatal(err)
	}
	want := hex.EncodeToString(data)
	for i, out := range outs {
		if out != want {
			t.Errorf("helper %d got %q, the file holds %q", i, out, want)
		}
	}
	if tmp, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".*")); len(tmp) != 0 {
		t.Errorf("temporary files %v", tmp)
	}
}

func TestCreateOnceGoroutines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets", keyFile)
	const n = 20
	res := make([][]byte, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() { res[i], errs[i] = createOnce(path, randomContent) })
	}
	wg.Wait()
	data, err := os.ReadFile(path) //nolint:gosec // test file
	if err != nil {
		t.Fatal(err)
	}
	for i := range n {
		if errs[i] != nil || !bytes.Equal(res[i], data) {
			t.Errorf("goroutine %d: %x %v, the file holds %x", i, res[i], errs[i], data)
		}
	}
	// A failing create stores nothing.
	other := filepath.Join(filepath.Dir(path), "other")
	if _, err := createOnce(other, func() ([]byte, error) { return nil, errors.New("no") }); err == nil {
		t.Fatal("error of create lost")
	}
	if _, err := os.Stat(other); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("file after a failed create: %v", err)
	}
}
