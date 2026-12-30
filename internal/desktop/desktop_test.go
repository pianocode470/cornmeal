package desktop

import (
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPathsForEachSystem(t *testing.T) {
	env := map[string]string{"LOCALAPPDATA": `C:\Users\jo\AppData\Local`}
	getenv := func(k string) string { return env[k] }
	withDocs := func(d string) bool { return strings.HasSuffix(d, "Documents") }
	noDocs := func(string) bool { return false }

	cases := []struct {
		goos   string
		exists func(string) bool
		home   string
		want   Paths
	}{
		{"linux", withDocs, "/home/jo", Paths{
			Home:    "/home/jo/.local/share/cornmeal",
			Bin:     "/home/jo/.local/bin/cornmeal",
			OldBin:  "/home/jo/.local/bin/foodsday",
			Data:    "/home/jo/.local/share/cornmeal/data",
			Recipes: "/home/jo/Documents/Recipes",
		}},
		{"linux", noDocs, "/home/jo", Paths{
			Home:    "/home/jo/.local/share/cornmeal",
			Bin:     "/home/jo/.local/bin/cornmeal",
			OldBin:  "/home/jo/.local/bin/foodsday",
			Data:    "/home/jo/.local/share/cornmeal/data",
			Recipes: "/home/jo/Recipes",
		}},
		{"darwin", withDocs, "/Users/jo", Paths{
			Home:    "/Users/jo/Library/Application Support/Cornmeal",
			Bin:     "/Users/jo/Applications/Cornmeal.app/Contents/MacOS/cornmeal",
			OldBin:  "/Users/jo/Applications/Foods Day.app/Contents/MacOS/foodsday",
			Data:    "/Users/jo/Library/Application Support/Cornmeal/data",
			Recipes: "/Users/jo/Documents/Recipes",
		}},
	}
	for _, c := range cases {
		got, err := pathsFor(c.goos, getenv, c.home, filepath.Join(c.home, "Documents"), c.exists)
		if err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("%s: got %+v\nwant %+v", c.goos, got, c.want)
		}
	}

	// Windows paths use backslashes, which filepath only joins with on
	// Windows, so only check the parts that matter here.
	win, err := pathsFor("windows", getenv, `C:\Users\jo`, `C:\Users\jo\Documents`, withDocs)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(win.Home, env["LOCALAPPDATA"]) || !strings.HasSuffix(win.Bin, "cornmeal.exe") {
		t.Errorf("windows: %+v", win)
	}

	// OneDrive moves Documents out of the home folder; recipes follow it.
	oneDrive := `C:\Users\jo\OneDrive\Documents`
	win, err = pathsFor("windows", getenv, `C:\Users\jo`, oneDrive, withDocs)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(win.Recipes, oneDrive) {
		t.Errorf("windows with OneDrive: recipes in %q, want under %q", win.Recipes, oneDrive)
	}

	if _, err := pathsFor("plan9", getenv, "/", "/Documents", withDocs); err == nil {
		t.Error("an unsupported system should say so")
	}
}

func TestXDGDataHome(t *testing.T) {
	getenv := func(k string) string {
		if k == "XDG_DATA_HOME" {
			return "/srv/xdg"
		}
		return ""
	}
	p, err := pathsFor("linux", getenv, "/home/jo", "", func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	if p.Home != "/srv/xdg/cornmeal" {
		t.Errorf("home %q", p.Home)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if _, found, err := LoadSettings(dir); err != nil || found {
		t.Fatalf("empty folder: found=%v err=%v", found, err)
	}
	if err := (Settings{Port: 8484}).Save(dir); err != nil {
		t.Fatal(err)
	}
	s, found, err := LoadSettings(dir)
	if err != nil || !found || s.Port != 8484 {
		t.Fatalf("got %+v found=%v err=%v", s, found, err)
	}
	os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"port": 0}`), 0o600)
	if _, _, err := LoadSettings(dir); err == nil {
		t.Error("a bad port should be an error")
	}
}

func TestChoosePortSkipsTakenPorts(t *testing.T) {
	p, err := choosePort(func(port int) bool { return port != 8080 })
	if err != nil || p != 8484 {
		t.Fatalf("got %d, %v; want 8484", p, err)
	}
	if _, err := choosePort(func(int) bool { return false }); err == nil {
		t.Error("no free port should be an error")
	}
}

func TestEnvPointsAtInstallFolders(t *testing.T) {
	p := Paths{Home: "/h", Data: "/h/data", Recipes: "/r"}
	env := p.Env(Settings{Port: 8485})
	if env["CORNMEAL_ADDR"] != ":8485" || env["CORNMEAL_DATA_DIR"] != "/h/data" || env["CORNMEAL_RECIPES_DIR"] != "/r" {
		t.Errorf("env %v", env)
	}
}

func TestPlistsAreValidXML(t *testing.T) {
	p := Paths{Home: "/Users/jo & co/Cornmeal", Bin: "/Users/jo & co/Applications/Cornmeal.app/Contents/MacOS/cornmeal"}
	for name, doc := range map[string]string{
		"launch agent": launchAgentPlist(p),
		"Info.plist":   InfoPlist("v1.2.3"),
	} {
		d := xml.NewDecoder(strings.NewReader(doc))
		d.Strict = true
		for {
			_, err := d.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("%s: %v\n%s", name, err, doc)
			}
		}
	}
	if !strings.Contains(launchAgentPlist(p), "jo &amp; co") {
		t.Error("paths must be escaped")
	}
	if !strings.Contains(InfoPlist("v1.2.3"), "<string>1.2.3</string>") {
		t.Error("version should drop the v")
	}
}

func TestSystemdUnitQuotesThePath(t *testing.T) {
	unit := systemdUnit(Paths{Bin: `/home/jo "x"/100%/cornmeal`})
	want := `ExecStart="/home/jo \"x\"/100%%/cornmeal" serve --desktop`
	if !strings.Contains(unit, want) {
		t.Errorf("unit:\n%s\nwant line %s", unit, want)
	}
}

func TestOpenLogStartsOverWhenLarge(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "logs"), 0o700)
	big := filepath.Join(dir, "logs", "cornmeal.log")
	os.WriteFile(big, bytes.Repeat([]byte("x"), maxLogBytes+1), 0o600)
	f, err := OpenLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if st, _ := os.Stat(big); st.Size() != 0 {
		t.Errorf("log should start over, size %d", st.Size())
	}
	if _, err := os.Stat(big + ".1"); err != nil {
		t.Errorf("older log should be kept: %v", err)
	}
}

// fakeService records what the installer asks the system to do.
type fakeService struct {
	calls []string
	paths Paths
}

func (f *fakeService) Register(v string, _ Settings) error {
	f.calls = append(f.calls, "register "+v)
	return nil
}
func (f *fakeService) Unregister() error { f.calls = append(f.calls, "unregister"); return nil }
func (f *fakeService) Start() error      { f.calls = append(f.calls, "start"); return nil }
func (f *fakeService) Stop() error       { f.calls = append(f.calls, "stop"); return nil }
func (f *fakeService) RunApart(program string, args ...string) error {
	f.calls = append(f.calls, "apart "+strings.Join(args, " "))
	return nil
}
func (f *fakeService) RemoveProgram() error {
	f.calls = append(f.calls, "remove")
	return os.Remove(f.paths.Bin)
}

func (f *fakeService) RemoveOld() error { f.calls = append(f.calls, "remove old"); return nil }

func testInstaller(t *testing.T) (*Installer, *fakeService, *[]string) {
	t.Helper()
	root := t.TempDir()
	self := filepath.Join(root, "Downloads", "Cornmeal.exe")
	os.MkdirAll(filepath.Dir(self), 0o755)
	os.WriteFile(self, []byte("program v1"), 0o755)
	p := Paths{
		Home:    filepath.Join(root, "app"),
		Bin:     filepath.Join(root, "bin", "cornmeal"),
		Data:    filepath.Join(root, "app", "data"),
		Recipes: filepath.Join(root, "Documents", "Recipes"),
	}
	svc := &fakeService{paths: p}
	var opened []string
	in := &Installer{
		Paths:   p,
		Version: "v1",
		Self:    self,
		Out:     io.Discard,
		svc:     svc,
		portFree: func(port int) bool {
			return port != 8080 // pretend 8080 is taken, as on many a NAS
		},
		waitHealthy: func(int, time.Duration) bool { return true },
		openBrowser: func(url string) error { opened = append(opened, url); return nil },
	}
	return in, svc, &opened
}

func TestInstallCopiesRegistersAndStarts(t *testing.T) {
	in, svc, opened := testInstaller(t)
	var out bytes.Buffer
	in.Out = &out

	if err := in.Launch(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(in.Paths.Bin); string(got) != "program v1" {
		t.Errorf("installed program holds %q", got)
	}
	if !dirExists(in.Paths.Data) {
		t.Errorf("%s was not created", in.Paths.Data)
	}
	// The recipes folder waits for first-time setup.
	if dirExists(in.Paths.Recipes) {
		t.Error("installing created a recipes folder")
	}
	s, found, _ := LoadSettings(in.Paths.Home)
	if !found || s.Port != 8484 || s.RecipesDir != "" {
		t.Errorf("settings %+v found=%v", s, found)
	}
	if strings.Join(svc.calls, ",") != "stop,register v1,start,remove old" {
		t.Errorf("calls %v", svc.calls)
	}
	if len(*opened) != 1 || (*opened)[0] != "http://localhost:8484/" {
		t.Errorf("opened %v", *opened)
	}
	msg := out.String()
	for _, want := range []string{"Finish setup", "http://localhost:8484/"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message lacks %q:\n%s", want, msg)
		}
	}
	if strings.Contains(msg, "Recipes") {
		t.Errorf("message names a recipes folder before setup:\n%s", msg)
	}
}

func TestUpdateKeepsPortAndReplacesProgram(t *testing.T) {
	in, svc, _ := testInstaller(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(in.Self, []byte("program v2"), 0o755)
	in.portFree = func(int) bool { return true } // 8080 is free now, but phones know 8484
	in.Version = "v2"
	svc.calls = nil
	s, err := in.Install()
	if err != nil {
		t.Fatal(err)
	}
	if s.Port != 8484 {
		t.Errorf("port changed to %d", s.Port)
	}
	if got, _ := os.ReadFile(in.Paths.Bin); string(got) != "program v2" {
		t.Errorf("installed program holds %q", got)
	}
	if strings.Join(svc.calls, ",") != "stop,register v2,start,remove old" {
		t.Errorf("calls %v", svc.calls)
	}
}

func TestLaunchFromInstalledCopyOpensTheApp(t *testing.T) {
	in, svc, opened := testInstaller(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	in.Self = in.Paths.Bin
	svc.calls = nil
	running := false
	in.waitHealthy = func(int, time.Duration) bool { return running }
	in.svc = startMarks{svc, &running}
	if err := in.Launch(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(svc.calls, ",") != "start" {
		t.Errorf("a stopped server should be started, calls %v", svc.calls)
	}
	if n := len(*opened); n != 1 {
		t.Errorf("browser opened %d times, want 1", n)
	}
}

// startMarks wraps fakeService so Start makes the server healthy.
type startMarks struct {
	*fakeService
	running *bool
}

func (s startMarks) Start() error { *s.running = true; return s.fakeService.Start() }

func TestOpenBeforeInstallSaysSo(t *testing.T) {
	in, _, _ := testInstaller(t)
	if err := in.Open(); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("got %v", err)
	}
}

func TestUninstallKeepsRecipesAndData(t *testing.T) {
	in, svc, _ := testInstaller(t)
	if _, err := in.Install(); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(in.Paths.Recipes, 0o755) // as first-time setup does
	os.WriteFile(filepath.Join(in.Paths.Recipes, "soup.pdf"), []byte("%PDF"), 0o644)
	svc.calls = nil
	if err := in.Uninstall(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(svc.calls, ",") != "stop,unregister,remove,remove old" {
		t.Errorf("calls %v", svc.calls)
	}
	if _, err := os.Stat(in.Paths.Bin); !os.IsNotExist(err) {
		t.Error("program should be removed")
	}
	if _, err := os.Stat(filepath.Join(in.Paths.Recipes, "soup.pdf")); err != nil {
		t.Error("recipes must be kept")
	}
	if !dirExists(in.Paths.Data) {
		t.Error("data must be kept")
	}
}

func TestStartFailureIsReported(t *testing.T) {
	in, svc, _ := testInstaller(t)
	in.waitHealthy = func(int, time.Duration) bool { return false }
	if _, err := in.Install(); err == nil || !strings.Contains(err.Error(), "did not start") {
		t.Fatalf("got %v", err)
	}
	if slices.Contains(svc.calls, "remove old") {
		t.Error("the old app was removed although the new one didn't start")
	}
}

// The launchd and systemd services only write files and run system tools,
// so they are checked here with a fake runner, on any system.
func TestLaunchdService(t *testing.T) {
	home := t.TempDir()
	p := Paths{
		Home: filepath.Join(home, "Library", "Application Support", "Cornmeal"),
		Bin:  filepath.Join(home, "Applications", macAppName, "Contents", "MacOS", "cornmeal"),
	}
	os.MkdirAll(filepath.Dir(p.Bin), 0o755)
	var ran []string
	l := &launchd{paths: p, home: home, uid: 501, run: func(name string, args ...string) error {
		ran = append(ran, name+" "+strings.Join(args, " "))
		return nil
	}}
	if err := l.Register("v1", Settings{Port: 8080}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "Applications", macAppName, "Contents", "Info.plist")); err != nil {
		t.Errorf("Info.plist: %v", err)
	}
	icon, err := os.ReadFile(filepath.Join(home, "Applications", macAppName, "Contents", "Resources", MacIconFile))
	if err != nil || !bytes.HasPrefix(icon, []byte("icns")) {
		t.Errorf("the app has no icon: %v", err)
	}
	agent, err := os.ReadFile(filepath.Join(home, "Library", "LaunchAgents", launchdLabel+".plist"))
	if err != nil || !strings.Contains(string(agent), "<string>--desktop</string>") {
		t.Errorf("launch agent: %v\n%s", err, agent)
	}
	l.Start()
	if len(ran) != 1 || !strings.HasPrefix(ran[0], "launchctl bootstrap gui/501 ") {
		t.Errorf("ran %v", ran)
	}
	if err := l.Unregister(); err != nil {
		t.Fatal(err)
	}
	if err := l.RemoveProgram(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, "Applications", macAppName)); !os.IsNotExist(err) {
		t.Error("app bundle should be removed")
	}
}

func TestSystemdService(t *testing.T) {
	root := t.TempDir()
	p := Paths{Bin: filepath.Join(root, "bin", "cornmeal")}
	var ran []string
	s := &systemd{paths: p, configDir: filepath.Join(root, "config"), run: func(name string, args ...string) error {
		ran = append(ran, name+" "+strings.Join(args, " "))
		return nil
	}}
	if err := s.Register("v1", Settings{Port: 8080}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "config", "systemd", "user", systemdUnitName)); err != nil {
		t.Fatal(err)
	}
	s.Start()
	want := []string{
		"systemctl --user daemon-reload",
		"systemctl --user enable cornmeal.service",
		"systemctl --user restart cornmeal.service",
	}
	if strings.Join(ran, "\n") != strings.Join(want, "\n") {
		t.Errorf("ran:\n%s", strings.Join(ran, "\n"))
	}
	if err := s.Unregister(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.unitPath()); !os.IsNotExist(err) {
		t.Error("unit should be removed")
	}
}

func TestInternetShortcut(t *testing.T) {
	got := internetShortcut("http://localhost:8484/", `C:\Users\jo\AppData\Local\Cornmeal\cornmeal.exe`)
	want := "[InternetShortcut]\r\nURL=http://localhost:8484/\r\nIconFile=C:\\Users\\jo\\AppData\\Local\\Cornmeal\\cornmeal.exe\r\nIconIndex=0\r\n"
	if got != want {
		t.Errorf("got %q", got)
	}
}

func TestSettingsRejectRelativeRecipesFolder(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"port":8080,"recipes_dir":"recipes"}`), 0o600)
	if _, _, err := LoadSettings(dir); err == nil {
		t.Error("a relative recipes folder should be refused")
	}
}

// People who installed the app when it was called Foods Day keep their
// folders; the program gets its new name.
func TestFoodsDayInstallsKeepTheirFolders(t *testing.T) {
	getenv := func(string) string { return "" }
	docs := "/home/jo/Documents"
	for _, c := range []struct{ goos, home, recipes string }{
		{"windows", "/home/jo/AppData/Local/Foods Day", docs + "/Foods Day Recipes"},
		{"darwin", "/home/jo/Library/Application Support/Foods Day", docs + "/Foods Day Recipes"},
		{"linux", "/home/jo/.local/share/foods-day", docs + "/Foods Day Recipes"},
	} {
		// Their own Recipes folder has nothing to do with the app.
		there := []string{docs, c.home, c.recipes, docs + "/Recipes"}
		p, err := pathsFor(c.goos, getenv, "/home/jo", docs, func(d string) bool { return slices.Contains(there, d) })
		if err != nil {
			t.Fatal(err)
		}
		if p.Home != c.home || p.Data != c.home+"/data" || p.Recipes != c.recipes {
			t.Errorf("%s: %+v", c.goos, p)
		}
		if !strings.Contains(filepath.Base(p.Bin), "cornmeal") || !strings.Contains(p.OldBin, "foodsday") {
			t.Errorf("%s: program %q, old program %q", c.goos, p.Bin, p.OldBin)
		}
	}
}

func TestLaunchdRemovesFoodsDay(t *testing.T) {
	home := t.TempDir()
	oldApp := filepath.Join(home, "Applications", "Foods Day.app")
	os.MkdirAll(filepath.Join(oldApp, "Contents", "MacOS"), 0o755)
	agents := filepath.Join(home, "Library", "LaunchAgents")
	os.MkdirAll(agents, 0o755)
	agent := filepath.Join(agents, "app.foodsday.server.plist")
	os.WriteFile(agent, nil, 0o644)
	var ran []string
	l := &launchd{home: home, uid: 501, run: func(name string, args ...string) error {
		ran = append(ran, strings.Join(args, " "))
		return nil
	}}
	l.Stop()
	if !slices.Contains(ran, "bootout gui/501/app.foodsday.server") {
		t.Errorf("old server not stopped, ran %v", ran)
	}
	for range 2 { // the second time there is nothing left to remove
		if err := l.RemoveOld(); err != nil {
			t.Fatal(err)
		}
	}
	if exists(oldApp) || exists(agent) {
		t.Error("the old app or its login item is still there")
	}
}

func TestSystemdRemovesFoodsDay(t *testing.T) {
	root := t.TempDir()
	unit := filepath.Join(root, "systemd", "user", "foodsday.service")
	os.MkdirAll(filepath.Dir(unit), 0o755)
	os.WriteFile(unit, nil, 0o644)
	bin := filepath.Join(root, "foodsday")
	os.WriteFile(bin, nil, 0o755)
	var ran []string
	s := &systemd{paths: Paths{OldBin: bin}, configDir: root, run: func(name string, args ...string) error {
		ran = append(ran, strings.Join(args, " "))
		return nil
	}}
	s.Stop()
	for range 2 {
		if err := s.RemoveOld(); err != nil {
			t.Fatal(err)
		}
	}
	want := "--user stop foodsday.service\n--user stop cornmeal.service\n--user disable foodsday.service\n--user daemon-reload"
	if strings.Join(ran, "\n") != want {
		t.Errorf("ran:\n%s", strings.Join(ran, "\n"))
	}
	if exists(unit) || exists(bin) {
		t.Error("the old service or program is still there")
	}
}
