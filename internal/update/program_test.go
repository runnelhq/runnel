package update

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The test binary also plays the installed program: with helperEnv it names a version or
// runs until its input ends.
const helperEnv = "RUNNEL_TEST_UPDATE_PROGRAM"

func TestMain(m *testing.M) {
	switch mode := os.Getenv(helperEnv); mode {
	case "":
		os.Exit(m.Run())
	case "wait":
		fmt.Println("started")
		_, _ = io.Copy(io.Discard, os.Stdin)
	default:
		if strings.Join(os.Args[1:], " ") != "version --short" {
			os.Exit(1)
		}
		fmt.Println(mode)
	}
}

func programFile(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runnel")
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	if err := os.WriteFile(path, data, 0o750); err != nil {
		t.Fatal(err)
	}
	return path
}

func checkFile(t *testing.T, path, want string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Errorf("%s: %.40q, %v; want %q", filepath.Base(path), got, err, want)
	}
}

// The program is replaced while it runs, and the running one goes on.
func TestInstallWhileRunning(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	program := programFile(t, binary)
	cmd := exec.Command(program)
	cmd.Env = append(os.Environ(), helperEnv+"=wait")
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := out.Read(make([]byte, 7)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(CheckFolder(program), CheckKept(program)); err != nil {
		t.Error(err)
	}
	staged, err := (&Archive{program: []byte("new")}).Stage(program)
	if err != nil {
		t.Fatal(err)
	}
	if err := staged.Install(); err != nil {
		t.Fatal(err)
	}
	staged.Discard() // does nothing any more
	checkFile(t, program, "new")
	if runtime.GOOS == "windows" {
		if err := CheckKept(program); err == nil || !strings.Contains(err.Error(), "still running") {
			t.Errorf("kept program runs: %v", err)
		}
	}
	// Back while it runs as well.
	if err := Exchange(program); err != nil {
		t.Fatal(err)
	}
	checkFile(t, Kept(program), "new")
	_ = in.Close()
	if err := cmd.Wait(); err != nil {
		t.Errorf("the running program: %v", err)
	}
	if info, err := os.Stat(program); err != nil || info.Size() != int64(len(binary)) {
		t.Errorf("program after the way back: %v", err)
	}
}

func TestStage(t *testing.T) {
	program := programFile(t, []byte("old"))
	staged, err := (&Archive{program: []byte("new")}).Stage(program)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(staged.Path()) != filepath.Dir(program) {
		t.Errorf("staged in %s", staged.Path())
	}
	if info, err := os.Stat(staged.Path()); runtime.GOOS != "windows" && (err != nil || info.Mode().Perm() != 0o750) {
		t.Errorf("permissions: %v, %v", info, err)
	}
	staged.Discard()
	if files, _ := os.ReadDir(filepath.Dir(program)); len(files) != 1 {
		t.Errorf("left: %v", files)
	}
}

// If the new program cannot take its place, the installed one is back.
func TestInstallFails(t *testing.T) {
	program := programFile(t, []byte("old"))
	staged := &Staged{path: filepath.Join(filepath.Dir(program), "missing"), program: program}
	if err := staged.Install(); err == nil {
		t.Error("installed a missing file")
	}
	checkFile(t, program, "old")
	if err := Exchange(program); err == nil {
		t.Error("exchanged with a missing file")
	}
	checkFile(t, program, "old")
	if files, _ := os.ReadDir(filepath.Dir(program)); len(files) != 1 {
		t.Errorf("left: %v", files)
	}
}

func TestProgramVersion(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(helperEnv, "v1.3.0")
	if got, err := ProgramVersion(t.Context(), self); err != nil || got != "v1.3.0" {
		t.Errorf("version %q, %v", got, err)
	}
	if _, err := ProgramVersion(t.Context(), programFile(t, []byte("no program"))); err == nil {
		t.Error("started a file that is no program")
	}
}

func TestKept(t *testing.T) {
	for program, want := range map[string]string{"runnel.exe": "runnel-old.exe", "Runnel.EXE": "Runnel-old.EXE", "runnel": "runnel-old", "runnel-1.3": "runnel-1.3-old"} {
		if got := Kept(program); got != want {
			t.Errorf("Kept(%s) = %s, want %s", program, got, want)
		}
		if got, ok := Installed(want); !ok || got != program {
			t.Errorf("Installed(%s) = %s, %v", want, got, ok)
		}
		if _, ok := Installed(program); ok {
			t.Errorf("%s is no kept program", program)
		}
	}
}
