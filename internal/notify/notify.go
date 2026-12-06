// Package notify — системные уведомления на macOS и Windows.
package notify

import (
	"os/exec"
	"runtime"
	"strings"
)

// Send показывает уведомление. Ошибки игнорируются: уведомление не должно ронять копирование.
func Send(title, text string) {
	switch runtime.GOOS {
	case "darwin":
		script := `display notification "` + esc(text) + `" with title "` + esc(title) + `"`
		exec.Command("osascript", "-e", script).Run()
	case "windows":
		// Тост через PowerShell с AppID самого PowerShell: работает без регистрации своей программы.
		ps := `$x=[Windows.UI.Notifications.ToastNotificationManager,Windows.UI.Notifications,ContentType=WindowsRuntime]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02);` +
			`$t=$x.GetElementsByTagName('text');$t.Item(0).AppendChild($x.CreateTextNode('` + psEsc(title) + `'))|Out-Null;` +
			`$t.Item(1).AppendChild($x.CreateTextNode('` + psEsc(text) + `'))|Out-Null;` +
			`[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe').Show([Windows.UI.Notifications.ToastNotification]::new($x))`
		cmd := exec.Command("powershell", "-NoProfile", "-WindowStyle", "Hidden", "-Command", ps)
		hide(cmd)
		cmd.Run()
	}
}

func esc(s string) string   { return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) }
func psEsc(s string) string { return strings.ReplaceAll(s, `'`, `''`) }
