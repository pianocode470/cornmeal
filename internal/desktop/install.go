package desktop

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// service is how each operating system starts Cornmeal at login and
// stops or starts it now: the registry on Windows, launchd on macOS and a
// systemd user service on Linux.
type service interface {
	// Register makes the installed program start at login and, where the
	// system has one, adds it to the list of installed apps.
	// It gets the settings for anything that needs the app's address.
	Register(version string, s Settings) error
	// Unregister undoes Register.
	Unregister() error
	// Start starts the installed server now.
	Start() error
	// Stop stops the installed server if it is running.
	Stop() error
	// RunApart starts a program that keeps running when the server is
	// stopped. The updater needs that, since it stops the server.
	RunApart(program string, args ...string) error
	// RemoveProgram deletes the installed program.
	RemoveProgram() error
	// RemoveOld removes the program, startup entry and menu entries of a
	// version from when the app was called Foods Day, if there is one.
	// Stop already stops it.
	RemoveOld() error
}

// Installer installs, opens and removes Cornmeal on this computer.
type Installer struct {
	Paths   Paths
	Version string
	// Self is the path of the running program.
	Self string
	// Out receives messages for people running it from a terminal.
	Out io.Writer

	svc         service
	portFree    func(int) bool
	waitHealthy func(port int, d time.Duration) bool
	openBrowser func(url string) error
	showMessage func(text string)

	// startWait is how long a started server gets to answer; 0 means
	// defaultStartWait.
	startWait      time.Duration
	runProgram     func(program string, args ...string) error
	runningVersion func(port int) (string, error)
}

const defaultStartWait = 20 * time.Second

// New returns an installer for this computer.
func New(version string, out io.Writer) (*Installer, error) {
	paths, err := DefaultPaths()
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("cannot find this program's own file: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	// A folder picked during first-time setup wins over the default.
	if settings, found, err := LoadSettings(paths.Home); err == nil && found {
		paths = paths.WithSettings(settings)
	}
	svc, err := newService(paths, self)
	if err != nil {
		return nil, err
	}
	return &Installer{
		Paths:       paths,
		Version:     version,
		Self:        self,
		Out:         out,
		svc:         svc,
		portFree:    portFree,
		waitHealthy: waitHealthy,
		openBrowser: openBrowser,
		showMessage: showMessage,

		runProgram:     runProgram,
		runningVersion: runningVersion,
	}, nil
}

// Installed reports whether the running program is the installed copy.
func (in *Installer) Installed() bool { return samePath(in.Self, in.Paths.Bin) }

// Install copies the program into place (or updates it), makes it start at
// login and starts it. It returns the settings the server runs with.
func (in *Installer) Install() (Settings, error) {
	for _, dir := range []string{in.Paths.Home, in.Paths.Data} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return Settings{}, fmt.Errorf("cannot create %s: %w", dir, err)
		}
	}
	settings, found, err := LoadSettings(in.Paths.Home)
	if err != nil {
		return Settings{}, err
	}
	// The recipes folder is left alone here: first-time setup chooses,
	// creates and saves it.
	in.Paths = in.Paths.WithSettings(settings)

	// Stop an older copy first, so its port counts as ours and its
	// program file can be replaced.
	in.svc.Stop()
	if !found {
		if settings.Port, err = choosePort(in.portFree); err != nil {
			return Settings{}, err
		}
		if err := settings.Save(in.Paths.Home); err != nil {
			return Settings{}, fmt.Errorf("cannot save settings: %w", err)
		}
	}

	if !in.Installed() {
		if err := copyFile(in.Self, in.Paths.Bin); err != nil {
			return Settings{}, fmt.Errorf("cannot copy Cornmeal to %s: %w", in.Paths.Bin, err)
		}
	}
	if err := in.svc.Register(in.Version, settings); err != nil {
		return Settings{}, fmt.Errorf("cannot make Cornmeal start at login: %w", err)
	}
	if err := in.svc.Start(); err != nil {
		return Settings{}, fmt.Errorf("cannot start Cornmeal: %w", err)
	}
	wait := in.startWait
	if wait == 0 {
		wait = defaultStartWait
	}
	if !in.waitHealthy(settings.Port, wait) {
		return Settings{}, fmt.Errorf("Cornmeal did not start; its log is in %s", filepath.Join(in.Paths.Home, "logs"))
	}
	// Only once the new one runs, so a failed update leaves a working app.
	if err := in.svc.RemoveOld(); err != nil && in.Out != nil {
		fmt.Fprintln(in.Out, "Cornmeal is running, but part of the old Foods Day app could not be removed:", err)
	}
	return settings, nil
}

// Launch is what happens when someone double-clicks Cornmeal. A freshly
// downloaded copy installs (or updates) itself;
// the installed copy starts the server if needed and opens the app.
func (in *Installer) Launch() error {
	if !in.Installed() {
		return in.InstallAndShow()
	}
	return in.Open()
}

// InstallAndShow installs Cornmeal, then shows where to open it and
// opens it in the browser.
func (in *Installer) InstallAndShow() error {
	settings, err := in.Install()
	if err != nil {
		return err
	}
	in.say(in.installedMessage(settings))
	in.openBrowser(LocalURL(settings.Port))
	return nil
}

// Open starts the installed server if it is not running and opens the app.
func (in *Installer) Open() error {
	settings, found, err := LoadSettings(in.Paths.Home)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("Cornmeal is not installed yet; run \"%s install\"", filepath.Base(in.Self))
	}
	if !in.waitHealthy(settings.Port, 0) {
		if err := in.svc.Start(); err != nil {
			return fmt.Errorf("cannot start Cornmeal: %w", err)
		}
		if !in.waitHealthy(settings.Port, defaultStartWait) {
			return fmt.Errorf("Cornmeal did not start; its log is in %s", filepath.Join(in.Paths.Home, "logs"))
		}
	}
	if err := in.openBrowser(LocalURL(settings.Port)); err != nil {
		// No browser here, such as a Linux server without a desktop.
		in.say("Cornmeal is running. Open it at " + LocalURL(settings.Port))
	}
	return nil
}

// Uninstall stops Cornmeal and removes the program. Recipes and data stay,
// because they are the person's own and a reinstall picks them up again.
func (in *Installer) Uninstall() error {
	in.svc.Stop()
	if err := in.svc.Unregister(); err != nil {
		return fmt.Errorf("cannot stop Cornmeal starting at login: %w", err)
	}
	if err := in.svc.RemoveProgram(); err != nil {
		return fmt.Errorf("cannot remove %s: %w", in.Paths.Bin, err)
	}
	if err := in.svc.RemoveOld(); err != nil {
		return fmt.Errorf("cannot remove the old Foods Day app: %w", err)
	}
	kept := in.Paths.Home
	if dirExists(in.Paths.Recipes) { // not there if setup was never finished
		kept = in.Paths.Recipes + "\n" + kept
	}
	in.say("Cornmeal is removed.\n\nAnything you added is still here, in case you want it back:\n" + kept +
		"\n\nDelete what you don't need.")
	return nil
}

func (in *Installer) installedMessage(s Settings) string {
	var b strings.Builder
	b.WriteString("Cornmeal is installed and running. It starts by itself when you sign in.\n\n")
	fmt.Fprintf(&b, "On this computer: %s\n", LocalURL(s.Port))
	if phone := PhoneURL(s.Port); phone != "" {
		fmt.Fprintf(&b, "On your phone (same Wi-Fi): %s\n", phone)
	}
	b.WriteString("\nNew here? Finish setup in your browser now: whoever opens Cornmeal first chooses its password.\n")
	if runtime.GOOS == "linux" {
		b.WriteString("\nTo keep it running after you sign out, run: loginctl enable-linger\n")
	}
	return b.String()
}

// say prints a message and, on Windows and macOS, also shows it in a
// window, since a double-clicked program has no terminal.
func (in *Installer) say(text string) {
	if in.Out != nil {
		fmt.Fprintln(in.Out, text)
	}
	if in.showMessage != nil {
		in.showMessage(text)
	}
}

// Fail shows an error the same way as other messages.
func (in *Installer) Fail(err error) {
	in.say("Cornmeal could not finish: " + err.Error())
}

// ShowMessage shows text in a window on Windows and macOS. main uses it for
// errors that happen before an Installer exists.
func ShowMessage(text string) { showMessage(text) }

// CanShowMessage says whether ShowMessage has a window to show. The systems
// that have one are the same ones that have a folder window.
func CanShowMessage() bool { return canBrowse }
