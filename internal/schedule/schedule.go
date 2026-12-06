// Package schedule — автозапуск фонового копирования средствами системы:
// launchd на macOS, «Планировщик заданий» на Windows. Программа в фоне не висит:
// система сама запускает «ZERKALO --run <id>» по расписанию.
package schedule

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const label = "ru.zerkalo.mirror."

// MinInterval — не чаще раза в 5 минут.
const MinInterval = 5

// Install создаёт или обновляет автозапуск зеркала.
func Install(id string, intervalMin int, exe string) error {
	if intervalMin < MinInterval {
		intervalMin = MinInterval
	}
	switch runtime.GOOS {
	case "darwin":
		return installLaunchd(id, intervalMin, exe)
	case "windows":
		return installSchtasks(id, intervalMin, exe)
	}
	return fmt.Errorf("автозапуск на %s не поддерживается", runtime.GOOS)
}

// Uninstall удаляет автозапуск зеркала. Отсутствие задания — не ошибка.
func Uninstall(id string) error {
	switch runtime.GOOS {
	case "darwin":
		p := plistPath(id)
		exec.Command("launchctl", "bootout", domain(), p).Run()
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	case "windows":
		cmd := exec.Command("schtasks", "/Delete", "/F", "/TN", taskName(id))
		hide(cmd)
		cmd.Run()
	}
	return nil
}

// Installed — есть ли автозапуск.
func Installed(id string) bool {
	switch runtime.GOOS {
	case "darwin":
		_, err := os.Stat(plistPath(id))
		return err == nil
	case "windows":
		cmd := exec.Command("schtasks", "/Query", "/TN", taskName(id))
		hide(cmd)
		return cmd.Run() == nil
	}
	return false
}

func domain() string { return "gui/" + strconv.Itoa(os.Getuid()) }

func plistPath(id string) string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", label+id+".plist")
}

func taskName(id string) string { return `ZERKALO\` + id }

// installLaunchd: запуск по интервалу и при подключении любого диска (StartOnMount),
// с пониженным приоритетом ввода-вывода, чтобы не тормозить работу. ProcessType Standard:
// при Background macOS душит процесс так, что 40-секундный прогон тянется больше 10 минут.
func installLaunchd(id string, intervalMin int, exe string) error {
	p := plistPath(id)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>` + label + id + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + xmlEsc(exe) + `</string>
		<string>--run</string>
		<string>` + id + `</string>
	</array>
	<key>StartInterval</key><integer>` + strconv.Itoa(intervalMin*60) + `</integer>
	<key>StartOnMount</key><true/>
	<key>RunAtLoad</key><false/>
	<key>ProcessType</key><string>Standard</string>
	<key>LowPriorityIO</key><true/>
	<key>Nice</key><integer>10</integer>
	<key>StandardOutPath</key><string>/dev/null</string>
	<key>StandardErrorPath</key><string>/dev/null</string>
</dict>
</plist>
`
	if err := os.WriteFile(p, []byte(plist), 0o644); err != nil {
		return err
	}
	exec.Command("launchctl", "bootout", domain(), p).Run()
	if out, err := exec.Command("launchctl", "bootstrap", domain(), p).CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func installSchtasks(id string, intervalMin int, exe string) error {
	args := []string{"/Create", "/F", "/TN", taskName(id),
		"/TR", fmt.Sprintf(`"%s" --run %s`, exe, id),
		"/SC", "MINUTE", "/MO", strconv.Itoa(intervalMin)}
	cmd := exec.Command("schtasks", args...)
	hide(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("schtasks: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func xmlEsc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
