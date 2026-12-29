package desktop

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// macAppName is the app bundle the Mac install creates in ~/Applications,
// so Cornmeal can be opened from Finder, Launchpad and Spotlight.
const macAppName = "Cornmeal.app"

// The names used when the app was called Foods Day.
const (
	oldMacAppName   = "Foods Day.app"
	oldLaunchdLabel = "app.foodsday.server"
)

// launchdLabel names the login item that keeps the server running.
const launchdLabel = "app.cornmeal.server"

// MacBundleID identifies the app to macOS. It must stay the same across
// versions, and code signing will use it later.
const MacBundleID = "app.cornmeal.desktop"

// launchd runs Cornmeal on macOS as a per-user launch agent: it starts at
// login and restarts if it crashes. No administrator password is needed.
type launchd struct {
	paths Paths
	home  string // the user's home folder
	uid   int
	run   func(name string, args ...string) error
}

func (l *launchd) plistPath() string { return l.agentPath(launchdLabel) }

func (l *launchd) agentPath(label string) string {
	return filepath.Join(l.home, "Library", "LaunchAgents", label+".plist")
}

func (l *launchd) domain() string { return "gui/" + strconv.Itoa(l.uid) }

func (l *launchd) Register(version string, _ Settings) error {
	// The program sits in an app bundle; write its Info.plist so macOS
	// treats it as an app rather than a loose program.
	bundle := filepath.Dir(filepath.Dir(l.paths.Bin))
	if err := os.WriteFile(filepath.Join(bundle, "Info.plist"), []byte(InfoPlist(version)), 0o644); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.plistPath()), 0o755); err != nil {
		return err
	}
	return os.WriteFile(l.plistPath(), []byte(launchAgentPlist(l.paths)), 0o644)
}

func (l *launchd) Unregister() error {
	l.run("launchctl", "bootout", l.domain()+"/"+launchdLabel)
	if err := os.Remove(l.plistPath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (l *launchd) Start() error {
	if err := l.run("launchctl", "bootstrap", l.domain(), l.plistPath()); err != nil {
		// Already loaded: restart it instead.
		return l.run("launchctl", "kickstart", "-k", l.domain()+"/"+launchdLabel)
	}
	return nil
}

func (l *launchd) Stop() error {
	if exists(l.agentPath(oldLaunchdLabel)) {
		l.run("launchctl", "bootout", l.domain()+"/"+oldLaunchdLabel)
	}
	return l.run("launchctl", "bootout", l.domain()+"/"+launchdLabel)
}

// RunApart starts the program as its own one-time launchd job, so stopping
// the server's job doesn't take it along. Its plist is kept out of
// LaunchAgents, so it doesn't run again at the next login.
func (l *launchd) RunApart(program string, args ...string) error {
	label := launchdLabel + ".update"
	var list strings.Builder
	for _, a := range append([]string{program}, args...) {
		list.WriteString("\t\t<string>" + xmlText(a) + "</string>\n")
	}
	path := filepath.Join(l.paths.Home, updatesFolder, "updater.plist")
	if err := os.WriteFile(path, []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>`+label+`</string>
	<key>ProgramArguments</key>
	<array>
`+list.String()+`	</array>
	<key>RunAtLoad</key>
	<true/>
</dict>
</plist>
`), 0o644); err != nil {
		return err
	}
	l.run("launchctl", "bootout", l.domain()+"/"+label) // from an earlier update
	return l.run("launchctl", "bootstrap", l.domain(), path)
}

func (l *launchd) RemoveProgram() error {
	return os.RemoveAll(filepath.Join(l.home, "Applications", macAppName))
}

func (l *launchd) RemoveOld() error {
	if err := removeIfThere(l.agentPath(oldLaunchdLabel)); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(l.home, "Applications", oldMacAppName))
}

// launchAgentPlist is the launch agent that runs the server at login.
func launchAgentPlist(p Paths) string {
	logs := filepath.Join(p.Home, "logs")
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + launchdLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + xmlText(p.Bin) + `</string>
		<string>serve</string>
		<string>--desktop</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>ProcessType</key>
	<string>Background</string>
	<key>StandardErrorPath</key>
	<string>` + xmlText(filepath.Join(logs, "crash.log")) + `</string>
</dict>
</plist>
`
}

// InfoPlist describes the Cornmeal app bundle to macOS. LSUIElement keeps
// it out of the Dock: opening it only shows a message or the browser.
func InfoPlist(version string) string {
	v := strings.TrimPrefix(version, "v")
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key>
	<string>Cornmeal</string>
	<key>CFBundleDisplayName</key>
	<string>Cornmeal</string>
	<key>CFBundleIdentifier</key>
	<string>` + MacBundleID + `</string>
	<key>CFBundleExecutable</key>
	<string>cornmeal</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>CFBundleShortVersionString</key>
	<string>` + xmlText(v) + `</string>
	<key>CFBundleVersion</key>
	<string>` + xmlText(v) + `</string>
	<key>LSMinimumSystemVersion</key>
	<string>12.0</string>
	<key>LSUIElement</key>
	<true/>
</dict>
</plist>
`
}

func xmlText(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}
