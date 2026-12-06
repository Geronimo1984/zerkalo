package mirror

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/text/unicode/norm"
)

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("нет файла %s: %v", path, err)
	}
	return string(b)
}

func exists(path string) bool { _, err := os.Stat(path); return err == nil }

func setup(t *testing.T) (src, dst string) {
	t.Helper()
	root := t.TempDir()
	src, dst = filepath.Join(root, "src"), filepath.Join(root, "dst")
	write(t, filepath.Join(src, "a.txt"), "A1")
	write(t, filepath.Join(src, "dir", "b.txt"), "B1")
	if err := Init(dst, "test"); err != nil {
		t.Fatal(err)
	}
	return
}

func run(t *testing.T, src, dst string, now time.Time) *Result {
	t.Helper()
	res, err := Run(context.Background(), Options{Src: src, Dst: dst, KeepDays: 7, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Failed) > 0 {
		t.Fatalf("ошибки: %v", res.Failed)
	}
	return res
}

func TestFirstRunAndIdempotent(t *testing.T) {
	src, dst := setup(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	res := run(t, src, dst, now)
	if res.Copied != 2 {
		t.Fatalf("скопировано %d, ждали 2", res.Copied)
	}
	if read(t, filepath.Join(dst, "current", "dir", "b.txt")) != "B1" {
		t.Fatal("содержимое не совпало")
	}
	res = run(t, src, dst, now.Add(time.Minute))
	if res.Copied+res.Updated+res.Deleted != 0 {
		t.Fatalf("повторный прогон что-то менял: %+v", res)
	}
	if exists(filepath.Join(dst, "versions")) && len(Versions(dst)) != 0 {
		t.Fatal("версии появились без изменений")
	}
}

func TestUpdateKeepsOldVersion(t *testing.T) {
	src, dst := setup(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	run(t, src, dst, now)
	write(t, filepath.Join(src, "a.txt"), "A2-новее")
	res := run(t, src, dst, now.Add(time.Hour))
	if res.Updated != 1 {
		t.Fatalf("обновлено %d", res.Updated)
	}
	if read(t, filepath.Join(dst, "current", "a.txt")) != "A2-новее" {
		t.Fatal("новая версия не скопирована")
	}
	v := Versions(dst)
	if len(v) != 1 || read(t, filepath.Join(dst, "versions", v[0], "a.txt")) != "A1" {
		t.Fatalf("старая версия не сохранена: %v", v)
	}
}

func TestDeleteGoesToVersions(t *testing.T) {
	src, dst := setup(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	run(t, src, dst, now)
	os.RemoveAll(filepath.Join(src, "dir"))
	res := run(t, src, dst, now.Add(time.Hour))
	if res.Deleted != 1 { // папка целиком, одним переносом
		t.Fatalf("удалено %d", res.Deleted)
	}
	if exists(filepath.Join(dst, "current", "dir")) {
		t.Fatal("папка осталась в зеркале")
	}
	v := Versions(dst)
	if read(t, filepath.Join(dst, "versions", v[0], "dir", "b.txt")) != "B1" {
		t.Fatal("удалённый файл не сохранён в версиях")
	}
}

func TestTypeChangeFileToDir(t *testing.T) {
	src, dst := setup(t)
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	run(t, src, dst, now)
	os.Remove(filepath.Join(src, "a.txt"))
	write(t, filepath.Join(src, "a.txt", "inner.txt"), "I")
	run(t, src, dst, now.Add(time.Hour))
	if read(t, filepath.Join(dst, "current", "a.txt", "inner.txt")) != "I" {
		t.Fatal("файл не заменился папкой")
	}
}

func TestNoMarkerRefuses(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	write(t, filepath.Join(src, "a.txt"), "A")
	dst := filepath.Join(root, "unplugged")
	_, err := Run(context.Background(), Options{Src: src, Dst: dst})
	if !errors.Is(err, ErrNoMarker) {
		t.Fatalf("ждали ErrNoMarker, получили %v", err)
	}
	if exists(dst) {
		t.Fatal("без метки создана папка назначения")
	}
}

func TestEmptySourceRefuses(t *testing.T) {
	src, dst := setup(t)
	run(t, src, dst, time.Now())
	os.RemoveAll(src)
	os.MkdirAll(src, 0o755)
	_, err := Run(context.Background(), Options{Src: src, Dst: dst})
	if !errors.Is(err, ErrEmptySource) {
		t.Fatalf("ждали ErrEmptySource, получили %v", err)
	}
	if !exists(filepath.Join(dst, "current", "a.txt")) {
		t.Fatal("зеркало стёрто пустым источником")
	}
}

func TestInitRefusesForeignFolder(t *testing.T) {
	dst := t.TempDir()
	write(t, filepath.Join(dst, "1c_conf", "x.bsl"), "чужое")
	if err := Init(dst, "x"); !errors.Is(err, ErrForeignDst) {
		t.Fatalf("ждали ErrForeignDst, получили %v", err)
	}
}

func TestInitAcceptsOldScriptLayout(t *testing.T) {
	dst := t.TempDir()
	write(t, filepath.Join(dst, "current", "a.txt"), "A")
	os.MkdirAll(filepath.Join(dst, "versions", "2026-12-06_2104"), 0o755)
	write(t, filepath.Join(dst, ".DS_Store"), "")
	if err := Init(dst, "x"); err != nil {
		t.Fatal(err)
	}
}

func TestExcludes(t *testing.T) {
	src, dst := setup(t)
	write(t, filepath.Join(src, "app", "node_modules", "big.js"), "x")
	write(t, filepath.Join(src, ".DS_Store"), "x")
	run(t, src, dst, time.Now())
	if exists(filepath.Join(dst, "current", "app", "node_modules")) || exists(filepath.Join(dst, "current", ".DS_Store")) {
		t.Fatal("исключения скопированы")
	}
}

func TestUnicodeNormalizationNoLoop(t *testing.T) {
	src, dst := setup(t)
	name := "Отчёт_й.txt"
	write(t, filepath.Join(src, norm.NFD.String(name)), "R")
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	run(t, src, dst, now)
	// Диск назначения мог сохранить имя в другой форме — эмулируем exFAT.
	cur := filepath.Join(dst, "current")
	nfd, nfc := filepath.Join(cur, norm.NFD.String(name)), filepath.Join(cur, norm.NFC.String(name))
	if exists(nfd) && nfd != nfc {
		st, _ := os.Stat(nfd)
		os.Rename(nfd, nfc+".x")
		os.Rename(nfc+".x", nfc)
		os.Chtimes(nfc, st.ModTime(), st.ModTime())
	}
	res := run(t, src, dst, now.Add(time.Hour))
	if res.Copied+res.Updated+res.Deleted != 0 {
		t.Fatalf("разная форма Unicode вызвала перекопирование: %+v", res)
	}
}

func TestPruneOldVersions(t *testing.T) {
	src, dst := setup(t)
	old := filepath.Join(dst, "versions", "2026-11-01_1200")
	write(t, filepath.Join(old, "a.txt"), "старьё")
	fresh := filepath.Join(dst, "versions", "2026-12-05_1200")
	write(t, filepath.Join(fresh, "a.txt"), "свежее")
	res := run(t, src, dst, time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local))
	if res.Pruned != 1 || exists(old) || !exists(fresh) {
		t.Fatalf("чистка версий неверна: pruned=%d", res.Pruned)
	}
}

func TestLock(t *testing.T) {
	src, dst := setup(t)
	unlock, err := lock(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if _, err := Run(context.Background(), Options{Src: src, Dst: dst}); !errors.Is(err, ErrLocked) {
		t.Fatalf("ждали ErrLocked, получили %v", err)
	}
}

func TestCancelLeavesNoTmp(t *testing.T) {
	src, dst := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	Run(ctx, Options{Src: src, Dst: dst})
	filepath.Walk(dst, func(p string, info os.FileInfo, err error) error {
		if filepath.Ext(p) == tmpSuffix {
			t.Fatalf("остался временный файл %s", p)
		}
		return nil
	})
}

func TestStaleLockOfDeadProcessIsRemoved(t *testing.T) {
	src, dst := setup(t)
	// pid, которого точно нет
	write(t, filepath.Join(dst, lockName), "999999\n")
	if _, err := Run(context.Background(), Options{Src: src, Dst: dst}); err != nil {
		t.Fatalf("блокировка мёртвого процесса не снята: %v", err)
	}
}
