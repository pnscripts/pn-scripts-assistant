package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pn-scripts-assistant/internal/brain/protect"
)

/*
 * Review 1 of fix/after-2.0.4: with the switches of rd and del read rightly
 * nothing asked any more about a line that had left the goal's folder in a way
 * that is not followed. All of these are asked about.
 */
func TestADeletionAfterTheFolderIsLeftIsAskedAbout(t *testing.T) {
	for _, dir := range []string{`C:\goal dir`, `C:\goal`} {
		for _, line := range []string{
			`cd.. & rd /s /q build`, `cd\other & del /q x`, `cd..\.. && rd /s /q x`, `cd/d D:\other && del /f /q *.log`, `D: & del /f /s /q *.*`, `D: & cd tmp & rd /s /q x`,
			`cd /d D: & rd /s /q x`, `pushd D: & rd /s /q x`, `rd /s /q D:`, `del /s /q D:`, `rd /s /q C:`, `rd /s /q C:..\x`, `rd /s /q !TEMP!`, `set X=C:\other& rd /s /q !X!`, `start "" /d C:\other cmd /c rd /s /q x`,
			`start "" /dC:\other cmd /c rd /s /q x`, `start /D"C:\other" cmd /c rd /s /q x`, `start /wait /d .. cmd /c rd /s /q x`, `subst X: C:\other & X: & rd /s /q x`, `cmd /k "cd.. & rd /s /q x"`, `echo cd.. ^& rd /s /q x | cmd`, `(echo cd .. & echo rd /s /q x) | cmd`,
			// Without a switch too, where the reading can tell.
			`cd.. & rd build`, `cd\other & del x`, `cd/d D:\other & del x`, `chdir.. & del x`, `chdir\ & del x`, `pushd..\other & del x`, `cd. .\.. & del x`, `D: & del x`, `@D: & del x`, `if exist x cd.. & del x`, `rd D:`, `rd !X!`, `cd !X! & del x`,
			`cd /d D:\x & cd C:\goal & del x`, `cd "..\x" & del y`, `cd"..\x" & del y`, `cd;.. & del x`, `cd=.. & del x`, `cd sub dir\..\..\.. & del x`, `start "" /d C:\other cmd /c rd x`, `C^:& D: & del x`,
			// Known names, each of which may be a batch file in the folder.
			`test & rd /s /q build`, `call test && rd /s /q build`, `test && del /q x`, `test || rd /s /q x`, `test&rd/s/q x`, `test | rd /s /q x`, `(test) & rd /s /q x`, `if exist x test & rd /s /q x`, `>nul test & rd /s /q x`, `@test & rd /s /q x`, `test;x & rd /s /q y`,
			`godot --version & rd /s /q build`, `npm run build & rd /s /q tmp`, `git status && del /q x`, `python x.py & rd /s /q y`, `deactivate & rd /s /q x`, `ls & rd /s /q x`, `cmd /c "test & rd /s /q x"`, `cmd /c echo x & rd /s /q y`, `powershell -Command dir & rd /s /q x`, `forfiles /c "cmd /c echo @file" & rd /s /q x`,
			`call echo x & rd /s /q y`, `if exist x call echo & rd /s /q y`, `if exist x (call echo) & rd /s /q y`, `@call echo & rd /s /q y`, `call rd /s /q x & rd /s /q y`, `"echo" & rd /s /q x`, `"cd" sub & rd /s /q x`, `echo.exe & rd /s /q x`, `echo. & rd /s /q x`, `t"es"t & rd /s /q x`, `test=1 & rd /s /q x`, `echo x | cmd & test & rd /s /q x`, `nice test & rd /s /q x`, `cd sub & test & rd /s /q x`,
			// Something that may have left it, or made a way out.
			`call build.bat & rd /s /q x`, `build.cmd & rd /s /q x`, `.\build & del /q x`, `build & del /q x`, `setlocal & cd sub & endlocal & rd /s /q x`, `mklink /j out C:\other & rd /s /q out\x`, `cd sub & rd /s /q ..\x`, `cd ... & rd /s /q x`, `cd sub & del /q x & cd .. & del /q y`,
			`for /r C:\other %i in (x) do rd /s /q x`, `c^d .. & rd /s /q x`, `runas /user:x "cmd /c rd /s /q x"`, `popd & del x`, `rd /s /q sub & D: & del /q x`, `bash -lc "cmd /c rd /s /q x"`,
		} {
			if why := asksIn(dir, "cmd", "/c", line); why == "" {
				t.Errorf("in %q, %s: not asked about", dir, line)
			}
		}

		for _, line := range []string{
			`cd..; cmd /c rd /s /q x`, `D:; cmd /c "rd /s /q x"`, `Set-Location D:; cmd /c rd /s /q x`, `Start-Process cmd -WorkingDirectory C:\other -ArgumentList '/c rd /s /q x'`, `Start-Process cmd -ArgumentList '/c rd /s /q x' -Wo C:\other`,
			`cd\; cmd /c rd /s /q x`, `sl ..; cmd /c rd /s /q x`, `Set-Location -Path ..; cmd /c rd /s /q x`, `Pop-Location -StackName x; cmd /c rd /s /q x`, `.\leave.ps1; cmd /c rd /s /q x`, `Start-Job { cmd /c rd /s /q x }`, `$a='..'; cmd /c rd /s /q @a`, `cmd /c ('rd /s /q .' + '.\x')`,
			`cd..; Remove-Item x`, `D:; Remove-Item x`, `cd\; Remove-Item x`, `Set-Location -StackName x; Remove-Item y`, `Start-Process cmd -WorkingDirectory C:\other -ArgumentList '/c rd x'`,
		} {
			for _, argv := range [][]string{{"powershell", "-Command", line}, {"pwsh", "-NoProfile", "-c", line}} {
				if why := asksIn(dir, argv...); why == "" {
					t.Errorf("in %q, %q: not asked about", dir, argv)
				}
			}
		}

		for _, argv := range [][]string{
			{"pwsh", "-WorkingDirectory", `C:\other`, "-Command", "cmd /c rd /s /q x"}, {"pwsh", "-wd", `C:\other`, "-c", "cmd /c rd /s /q x"}, {"pwsh", "-wd", `C:\other`, "-c", "Remove-Item x"}, {"pwsh", "-Wo", "sub", "-c", `. .\leave.ps1; Remove-Item x`}, {"cmd", "/c", "rd /s /q ..."}, {"cmd", "/c", `cd C:\goal\.. & del x`}, {"cmd", "/c", `del C:\goal\..\x`}, {"powershell", "-Command", "cd ...; Remove-Item x"}, {"pwsh", `-WorkingDirectory:C:\other`, "-c", "Remove-Item x"},
			{"env", "-C", `C:\other`, "cmd", "/c", "rd /s /q x"}, {"bash", "-lc", "cmd /c 'rd /s /q x'"}, {"cmd", "/c", "cd..", "&", "rd", "/s", "/q", "x"}, {"cmd", "/v:on", "/c", "rd /s /q !X!"},
			{"bash", "-c", "printf 'cd ..\nrd /s /q x\n' | cmd"}, {"bash", "-c", "cmd <<'E'\ncd ..\nrd /s /q x\nE"}, {"bash", "-c", `printf 'leave.bat\nrd /s /q x\n' | cmd`}, {"bash", "-c", "echo 'test & rd /s /q x' | cmd"}, {"bash", "-c", "cmd /c 'npm run build & rd /s /q x'"}, {"env", "A=1", "cmd", "/c", "test & rd /s /q x"}, {"cmd", "/c", "test", "&", "rd", "/s", "/q", "x"}, {"cmd", "/k", "test & rd /s /q x"}, {"powershell", "-Command", "'test & rd /s /q x' | cmd"}, {"powershell", "-Command", "npm run build; cmd /c rd /s /q x"}, {"bash", "-c", "{ echo cd ..; echo rd /s /q x; } | cmd"},
		} {
			if why := asksIn(dir, argv...); why == "" {
				t.Errorf("in %q, %q: not asked about", dir, argv)
			}
		}
	}
}

// And what stays in the goal's folder in a way that is seen is not.
func TestADeletionInAFolderOfTheGoalIsNotAskedAboutInCmd(t *testing.T) {
	for _, dir := range []string{`C:\goal dir`, `C:\goal`} {
		for _, line := range []string{
			`cd sub & rd /s /q x`, `cd /d sub & del /q x`, `cd/d "HERE\sub" & rd /s /q x`, `cd "HERE" && del /q *.obj`, `pushd sub & del /q x & popd`, `pushd sub & del /q x & popd & rd /s /q y`, `cd sub\deep & del /q x`, `cd "my files" & del /q x`,
			`rd /s /q build & mkdir build`, `if exist x (rd /s /q x) else del /q y`, `start "" cmd /c rd /s /q x`, `cd sub & del x & cd .. & del y`, `C: & del x`, `cd & del x`,
		} {
			line = strings.ReplaceAll(line, "HERE", dir)

			if why := asksIn(dir, "cmd", "/c", line); why != "" {
				t.Errorf("in %q, %s: asked about: %q", dir, line, why)
			}
		}

		for _, line := range []string{`cd sub; cmd /c rd /s /q x`, `cd sub; Remove-Item x`, `cmd /c "rd /s /q x"`, `Set-Location -Path sub; Remove-Item x`, `C:; Remove-Item x`} {
			if why := asksIn(dir, "powershell", "-Command", line); why != "" {
				t.Errorf("in %q, PowerShell, %s: asked about: %q", dir, line, why)
			}
		}
	}
}

// Review 1, note 1: a yes to a project in a protected place is good for an export
// into a short path in it, and for nothing that leads out of it.
func TestAnExportIntoAShortPathOfAProtectedProjectGoes(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	project := filepath.Join(t.TempDir(), "Work")
	os.MkdirAll(filepath.Join(project, "builds"), 0o755)
	os.WriteFile(filepath.Join(project, "project.godot"), []byte("config_version=5\n"), 0o644)

	keys := filepath.Join(filepath.Dir(project), ".ssh")
	os.MkdirAll(keys, 0o755)

	t.Cleanup(func() { protect.Use(protect.Choices{}) })

	refused := func(into string, allowed ...string) bool {
		t.Helper()
		protect.Use(protect.Choices{Extra: []string{project}, Allowed: allowed})

		raw := mustJSON(map[string]string{"project": project, "what": "export", "preset": "Web", "into": into})
		_, _, err := (GodotBuild{}).ExecuteShowing(context.Background(), raw)

		return err != nil && strings.Contains(err.Error(), "protected")
	}

	for _, into := range []string{"builds", "builds/game.html", "./new/x.zip"} {
		if refused(into, project) {
			t.Errorf("%s: refused after the yes to the project", into)
		}

		if !refused(into) {
			t.Errorf("%s: not refused with no yes", into)
		}
	}

	if !refused("../.ssh", project) || !refused(keys, project) {
		t.Error("the yes to the project was good for another protected place")
	}

	if err := os.Symlink(keys, filepath.Join(project, "out")); err == nil && !refused("out", project) {
		t.Error("the yes to the project was good for a link out of it")
	}
}
