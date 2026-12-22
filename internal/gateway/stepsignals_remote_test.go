package gateway

import "testing"

// Pluviophile's (Discord) probes of a Windows computer over ssh, as sent:
// dir, Get-ChildItem and a program's --version through cmd /c and
// powershell -Command, failing on a path that isn't there. Those are reads
// of a missing path, no failure of the turn; the one that runs the
// program (--status) still counts.
func TestStepsRemoteProbes(t *testing.T) {
	const ssh = `ssh -o BatchMode=yes -o ConnectTimeout=5 pc `
	for _, c := range []struct {
		name, command, result string
		sev                   float64
	}{
		{"1.1: runs ego-browser --status",
			ssh + `'powershell -NoProfile -Command "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; Get-Content C:\Users\28741\.local\bin\ego-browser.cmd; Write-Host "=== STATUS ==="; & C:\Users\28741\.local\bin\ego-browser.cmd --status 2>&1; Write-Host "=== FIND EGO.EXE ==="; Get-ChildItem -Path $env:LOCALAPPDATA -Filter ego.exe -Recurse -ErrorAction SilentlyContinue | Select-Object FullName"'`,
			"Exit code 1\nego-browser.cmd : The path cannot be traversed because it contains an untrusted mount point.", sevHard},
		{"1.2: dir",
			ssh + `'cmd /c "dir C:\Users\28741\.local\share\ego"'`,
			" 驱动器 C 中的卷没有标签。\n C:\\Users\\28741\\.local\\share\\ego 的目录\n2026/12/22  20:11    <DIR>          .", 0},
		{"1.3: Get-ChildItem of a missing folder, then --help",
			ssh + `'powershell -NoProfile -Command "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; Get-ChildItem "C:\Program Files\Citro Labs\ego lite\Application\0.6.3.17" | Select-Object Name; Write-Host "=== HELP ==="; & "C:\Program Files\Citro Labs\ego lite\Application\0.6.3.17\ego-browser.exe" --help 2>&1"'`,
			"Exit code 1\nGet-ChildItem : 找不到路径“C:\\Program Files\\Citro Labs\\ego lite\\Application\\0.6.3.17”，因为该路径不存在。", 0},
		{"1.3 in English",
			ssh + `'powershell -NoProfile -Command "Get-ChildItem "C:\Program Files\Citro Labs" -Recurse -Depth 3 -ErrorAction SilentlyContinue | Select-Object FullName; Test-Path "C:\Program Files\Citro Labs""'`,
			"Exit code 1\nGet-ChildItem : Cannot find path 'C:\\Program Files\\Citro Labs' because it does not exist.", 0},
		{"2.1: dir of a missing folder, then --version",
			ssh + `'cmd /c "dir C:\Users\28741\.local\share\ego\ego-skills && C:\Users\28741\.local\bin\ego-browser.cmd --version"'`,
			"Exit code 1\n C:\\Users\\28741\\.local\\share\\ego\\ego-skills 的目录\n\n找不到文件", 0},
		{"2.2: --version, then dir of a path written wrong",
			ssh + `'cmd /c "C:\Users\28741\.local\bin\ego-browser.cmd --version && dir "C:\Program Files\Citro Labs\ego lite\Application\0.6.5.39\ego-skills""'`,
			"Exit code 1\nego-browser 0.6.5.39\nchromium 158.0.8127.89\nnode v26.13.0\n文件名、目录名或卷标语法不正确。", 0},
		{"2.2 in English",
			ssh + `'cmd /c "dir C:\nope"'`,
			"Exit code 1\nThe system cannot find the path specified.", 0},
	} {
		step := bashCall(c.command, c.result)
		step.err = c.sev > 0 || c.result[:4] == "Exit"
		if got := turnStepsOf(stepReq(step)); got.Severity != c.sev {
			t.Errorf("%s: severity %v %v, want %v", c.name, got.Severity, got.Patterns, c.sev)
		}
	}
	// four reads and the probes that missed: not stalled
	read := toolStep{name: "Read", args: map[string]any{"file_path": "a.go"}, result: "package a"}
	probe := bashCall(ssh+`'cmd /c "dir C:\Users\28741\.local\share\ego\ego-skills && C:\Users\28741\.local\bin\ego-browser.cmd --version"'`,
		"Exit code 1\n C:\\Users\\28741\\.local\\share\\ego\\ego-skills 的目录\n\n找不到文件")
	probe.err = true
	if s := turnStepsOf(stepReq(read, read, read, read, read, read, probe)); s.stuck() != "" {
		t.Fatalf("probes: %q %+v", s.stuck(), s)
	}
}

// What goes through ssh, cmd.exe or PowerShell is a read only when every
// part of it is: a write, a run, a redirect, a block or an ssh option
// that runs something here keeps the output a signal.
func TestRetrievalThroughOtherShells(t *testing.T) {
	for _, c := range []struct {
		name string
		cmd  any
		want bool
	}{
		{"bash", `ssh pc cat /var/log/syslog`, true},
		{"bash", `ssh -p 2222 -i ~/.ssh/id pc 'tail -n 50 app.log | grep ERROR'`, true},
		{"bash", `ssh -tt -oBatchMode=yes me@pc ls`, true},
		{"bash", `ssh pc`, false},
		{"bash", `ssh pc 'cat a && pytest'`, false},
		{"bash", `ssh pc -o ProxyCommand=x ls`, false},
		{"bash", `ssh -o ProxyCommand='sh -c x' pc ls`, false},
		{"bash", `ssh -o 'LocalCommand rm x' -o PermitLocalCommand=yes pc ls`, false},
		{"bash", `ssh -N pc`, false},
		{"bash", `ssh pc 'cmd /c "del C:\x"'`, false},
		{"bash", `ssh pc 'cmd /c "dir > C:\x.txt"'`, false},
		{"bash", `ssh pc 'cmd /c "type x & del x"'`, false},
		{"bash", `ssh pc 'cmd /c "where git 2>nul"'`, true},
		{"bash", `ssh pc 'cmd /c "type x > nul.txt"'`, false},
		{"bash", `ssh pc 'cmd /c "dir 2>nul&& type a"'`, true},
		{"bash", `ssh pc 'cmd /k dir'`, false},
		{"bash", `ssh pc 'cmd /c "C:\x\run.bat"'`, false},
		{"bash", `ssh pc 'cmd /c "C:\x\run.bat --status"'`, false},
		{"bash", `ssh pc 'cmd /c "set PATH=x"'`, false},
		{"bash", `ssh pc 'powershell -Command "Remove-Item C:\x"'`, false},
		{"bash", `ssh pc 'powershell -Command "Get-Content x | Out-File y"'`, false},
		{"bash", `ssh pc 'powershell -Command "Get-Content x | Set-Content y"'`, false},
		{"bash", `ssh pc 'powershell -Command "Get-Content (Remove-Item x)"'`, false},
		{"bash", `ssh pc 'powershell -Command "Get-ChildItem | ForEach-Object { rm $_ }"'`, false},
		{"bash", `ssh pc 'powershell -Command "Get-Content x > y"'`, false},
		{"bash", `ssh pc 'powershell -Command "Get-Content x 2>$null"'`, true},
		{"bash", `ssh pc 'powershell -EncodedCommand ZABpAHIA'`, false},
		{"bash", `ssh pc 'powershell -File x.ps1'`, false},
		{"bash", `ssh pc 'powershell -Command "& C:\x.exe --status"'`, false},
		{"bash", `ssh pc 'powershell -Command "& C:\x.exe now --help"'`, false},
		{"bash", `ssh pc 'powershell -Command "& C:\x.exe --help &"'`, false},
		{"bash", `ssh pc 'powershell -Command ". C:\x.ps1"'`, false},
		{"bash", `ssh pc 'powershell -Command "$x = Stop-Computer"'`, false},
		{"bash", `ssh pc 'powershell -Command "$ProgressPreference = Stop-Computer"'`, false},
		{"bash", `ssh pc 'powershell -Command "$ErrorActionPreference=''Stop''; gci C:\ ; $env:PATH"'`, true},
		{"bash", `ssh pc 'powershell -Command "& git --version && Get-Command node"'`, true},
		{"bash", `cmd /c "dir /b C:\Users"`, true},
		{"bash", `pwsh -NoLogo -c "Get-Process | Sort-Object CPU | Select-Object -First 5"`, true},
		{"bash", `pwsh -c "Get-Process | Stop-Process"`, false},
		{"powershell", `Get-ChildItem -Recurse -Filter *.log | Select-String ERROR`, true},
		{"powershell", `Remove-Item -Recurse build`, false},
		{"powershell", `Get-Content a.txt; npm test`, false},
		{"powershell", []any{"Get-Content", "a.txt"}, false},
	} {
		if got := retrievalCall(c.name, c.cmd); got != c.want {
			t.Errorf("%s %v: %v, want %v", c.name, c.cmd, got, c.want)
		}
	}
	for _, text := range []string{
		"Get-ChildItem : 找不到路径“C:\\x”，因为该路径不存在。",
		"Get-ChildItem : Cannot find path 'C:\\x' because it does not exist.",
		"找不到文件", "File Not Found",
		"系统找不到指定的路径。", "The system cannot find the file specified.",
		"文件名、目录名或卷标语法不正确。", "The filename, directory name, or volume label syntax is incorrect.",
	} {
		if !missingFile(text) {
			t.Errorf("not a missing file: %q", text)
		}
	}
	if missingFile("ego-browser.cmd : The path cannot be traversed because it contains an untrusted mount point.") {
		t.Error("an untrusted mount point is a missing file")
	}
}
