package desktop

// selfDeleteCommand is the cmd.exe line that deletes the Windows program
// once it has stopped running. Windows won't delete a running program, and
// uninstall keeps running until the person closes its "Cornmeal is removed"
// window, which can take any amount of time. A fixed wait left cornmeal.exe
// behind whenever that window stayed open more than two seconds. So the line
// tries every two seconds, for up to an hour, and stops once the file is gone.
//
// It lives outside platform_windows.go so its test runs everywhere.
func selfDeleteCommand(bin string) string {
	q := `"` + bin + `"`
	return `cmd.exe /c for /l %i in (1,1,1800) do @(ping -n 3 127.0.0.1 >nul & del /f /q ` + q + ` 2>nul & if not exist ` + q + ` exit)`
}
