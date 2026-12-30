package pane

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// folders gives a temporary folder as programs use it, and one that is not.
func folders(t *testing.T) (temp, other string) {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder")
	}
	other, err = os.MkdirTemp(home, ".herdr-tuios-test-")
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(other) })
	temp = t.TempDir()
	t.Setenv("TMPDIR", temp)
	return temp, other
}

func write(t *testing.T, path string, n int) string {
	t.Helper()
	if err := os.WriteFile(path, make([]byte, n), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// sendFile has a program send the 1×1 picture in the file it names, and returns what went out.
func sendFile(t *testing.T, medium, path string) string {
	t.Helper()
	p := offline(t)
	done := make(chan string, 1)
	go func() {
		_, _ = fmt.Fprintf(p.term, "\x1b_Ga=T,i=5,f=32,s=1,v=1,t=%s;%s\x1b\\", medium, base64.StdEncoding.EncodeToString([]byte(path)))
		done <- sentTo(p)
	}()
	select {
	case sent := <-done:
		return sent
	case <-time.After(5 * time.Second):
		t.Fatal("no answer in 5 s")
		return ""
	}
}

func TestPictureFilesThatAreShown(t *testing.T) {
	temp, other := folders(t)
	name := "tty-graphics-protocol-1"
	file := write(t, filepath.Join(other, "picture"), 4)
	link := filepath.Join(temp, "link")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{file, link} {
		if sent := sendFile(t, "f", path); !strings.Contains(sent, "a=t,") || !strings.Contains(sent, ";AAAAAA==") {
			t.Errorf("%s not sent: %q", path, sent)
		}
		if _, err := os.Stat(path); err != nil {
			t.Errorf("a file that isn't temporary has to stay: %v", err)
		}
	}
	tmp := write(t, filepath.Join(temp, name), 4)
	if sent := sendFile(t, "t", tmp); !strings.Contains(sent, ";AAAAAA==") {
		t.Errorf("temporary file not sent: %q", sent)
	}
	if _, err := os.Stat(tmp); err == nil {
		t.Error("a temporary file is the terminal's to delete")
	}
}

func TestPictureFilesThatAreNotTaken(t *testing.T) {
	temp, other := folders(t)
	name := "tty-graphics-protocol-1"
	kept := write(t, filepath.Join(other, name), 4)
	up := strings.Repeat("/..", strings.Count(temp, "/")+3)
	folder := filepath.Join(temp, "folder")
	if err := os.Symlink(other, folder); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(temp, name+"-link")
	if err := os.Symlink(kept, link); err != nil {
		t.Fatal(err)
	}
	plain := write(t, filepath.Join(temp, "plain"), 4)
	large := filepath.Join(temp, name+"-large")
	write(t, large, 0)
	if err := os.Truncate(large, maxPicture+1); err != nil {
		t.Fatal(err)
	}
	pipe := filepath.Join(temp, name+"-pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(temp)
	write(t, name+"-near", 4)
	for _, c := range []struct{ what, medium, path, file string }{
		{"up and out", "t", temp + up + kept, kept},
		{"through a linked folder", "t", filepath.Join(folder, name), kept},
		{"a link", "t", link, kept},
		{"another folder", "t", kept, kept},
		{"another name", "t", plain, plain},
		{"not absolute", "t", name + "-near", filepath.Join(temp, name+"-near")},
		{"not absolute, to stay", "f", name + "-near", filepath.Join(temp, name+"-near")},
		{"a name of shared memory", "s", kept, kept},
		{"too large", "t", large, large},
		{"too large, to stay", "f", large, large},
		{"a pipe", "t", pipe, pipe},
		{"a pipe, to stay", "f", pipe, pipe},
		{"a folder", "f", other, other},
		{"a device", "f", "/dev/zero", "/dev/zero"},
	} {
		t.Run(c.what, func(t *testing.T) {
			if c.file == kept || c.file == plain { // whatever the one before did
				write(t, c.file, 4)
			}
			sent := sendFile(t, c.medium, c.path)
			if _, err := os.Lstat(c.file); err != nil {
				t.Fatalf("the file has to stay: %v", err)
			}
			if sent != "" {
				t.Fatalf("sent %.80q", sent)
			}
		})
	}
	if _, err := os.Lstat(link); err != nil {
		t.Errorf("the link has to stay: %v", err)
	}
}

// Many files named at once are read only as far as what waits to go out has room.
func TestManyPictureFilesAtOnce(t *testing.T) {
	temp, _ := folders(t)
	file := filepath.Join(temp, "large")
	write(t, file, 0)
	if err := os.Truncate(file, maxPicture); err != nil {
		t.Fatal(err)
	}
	p := offline(t)
	one := fmt.Sprintf("\x1b_Ga=t,i=5,f=32,s=1,v=1,t=f;%s\x1b\\", base64.StdEncoding.EncodeToString([]byte(file)))
	_, _ = p.term.Write([]byte(strings.Repeat(one, 6)))
	n := 0
	for _, b := range p.takeKitty() {
		n += len(b)
	}
	if n == 0 || n > maxWaiting {
		t.Fatalf("%d bytes wait, the limit is %d", n, maxWaiting)
	}
}

// An upload that never ends is dropped whole, and the picture after it shows.
func TestAnEndlessUpload(t *testing.T) {
	p := offline(t)
	part := []byte("\x1b_Gm=1;" + strings.Repeat("A", 1<<20) + "\x1b\\")
	_, _ = p.term.Write([]byte("\x1b_Ga=T,i=5,f=32,s=1,v=1,m=1;AAAA\x1b\\"))
	most := 0
	for range maxUpload/len(part) + 20 {
		_, _ = p.term.Write(part)
		most = max(most, len(p.kitty.upload))
	}
	if most > maxUpload {
		t.Fatalf("%d bytes kept, the limit is %d", most, maxUpload)
	}
	_, _ = p.term.Write([]byte("\x1b_Gm=0;AAAA\x1b\\"))
	if sent := sentTo(p); sent != "" {
		t.Fatalf("part of it was sent: %.80q", sent)
	}
	_, _ = p.term.Write([]byte("\x1b_Ga=T,i=6," + twoByTwo))
	if n := drawn(p); len(n) != 1 {
		t.Fatalf("the next picture doesn't show: %v", n)
	}
}

// What comes after an upload's first part is only ever more of its data.
func TestLaterPartsAreOnlyData(t *testing.T) {
	p := offline(t)
	_, _ = p.term.Write([]byte("\x1b_Ga=t,i=5,f=32,s=1,v=1,m=1;AAAA\x1b\\\x1b_Ga=d,d=I,i=65540,m=1;AAAA\x1b\\\x1b_Gm=0;AA==\x1b\\"))
	sent := sentTo(p)
	if strings.Contains(sent, "a=d") || strings.Contains(sent, "65540") {
		t.Fatalf("a command went through: %q", sent)
	}
	if strings.Count(sent, "\x1b_G") != 3 || !strings.Contains(sent, "\x1b_Gm=1;AAAA\x1b\\\x1b_Gm=0;AA==\x1b\\") {
		t.Fatalf("the parts: %q", sent)
	}
}

// A command holds letters, digits and signs only. One with anything else is
// dropped, with the upload it belongs to, and the picture after it shows.
func TestCommandsWithOtherBytes(t *testing.T) {
	const keys, data = "a=T,i=5,f=32,s=1,v=1", "AAAA"
	for _, b := range []string{"\x9c", "\x90", "\u009c", "\a", "\x7f", "\x00"} {
		for where, sent := range map[string]string{
			"the only part's data":  keys + ";AA" + b + "AAAA==",
			"the first part's":      keys + ",m=1;AA" + b + "AA\x1b\\\x1b_Gm=0;AA==",
			"a later part's":        keys + ",m=1;" + data + "\x1b\\\x1b_Gm=1;AA" + b + "AA\x1b\\\x1b_Gm=0;AA==",
			"the last part's":       keys + ",m=1;" + data + "\x1b\\\x1b_Gm=0;A" + b + "A==",
			"the keys":              keys + ",X=1" + b + ";AAAAAA==",
			"the first part's keys": keys + ",m=1,X=1" + b + ";" + data + "\x1b\\\x1b_Gm=0;AA==",
			"a later part's keys":   keys + ",m=1;" + data + "\x1b\\\x1b_Gm=1,q=2" + b + ";AAAA\x1b\\\x1b_Gm=0;AA==",
		} {
			t.Run(fmt.Sprintf("%q in %s", b, where), func(t *testing.T) {
				p := offline(t)
				_, _ = p.term.Write([]byte("\x1b_G" + sent + "\x1b\\"))
				if out := sentTo(p); out != "" {
					t.Errorf("sent %q", out)
				}
				_, _ = p.term.Write([]byte("\x1b_Ga=T,i=6," + twoByTwo))
				if out := sentTo(p); !strings.Contains(out, "a=p,") || len(drawn(p)) != 1 {
					t.Errorf("the next picture doesn't show: %q", out)
				}
			})
		}
	}
	// Lines may be broken.
	p := offline(t)
	_, _ = p.term.Write([]byte("\x1b_G" + keys + ";AAAA\r\nAA==\x1b\\"))
	if out := sentTo(p); !strings.Contains(out, "a=p,") {
		t.Errorf("data in lines isn't sent: %q", out)
	}
}
