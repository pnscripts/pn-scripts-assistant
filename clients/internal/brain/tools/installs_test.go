package tools

import (
	"encoding/json"
	"strings"
	"testing"
)

func consentOf(argv ...string) string {
	raw, _ := json.Marshal(commandArgs{Argv: argv, Dir: "/p"})

	return ConsentFor(RunCommand{}, raw)
}

/*
 * The Permissions screen says that installing is asked every time. For the
 * assistant's own tools it was; a command that installs ("pip install",
 * "npm install -g", "flatpak install") ran unasked once running commands
 * was allowed (review of 2.0.2, F21).
 */
func TestACommandThatInstallsAProgramIsAskedEveryTime(t *testing.T) {
	for _, line := range []string{
		"pip install requests", "pip3 install --user requests", "/usr/bin/pip3.12 install x", "pip --no-cache-dir install x",
		"python3 -m pip install -U x", "py -3 -m pip install x", "pipx install black", "uv tool install ruff", "conda install -y numpy",
		"npm install -g typescript", "npm i --global x", "npm -g install x", "npm install --location=global x", "npm --location global add x",
		"pnpm add -g x", "yarn global add x", "bun add -g x", "gem install rails", "cargo install ripgrep", "go install example.com/x@latest",
		"dotnet tool install -g x", "composer global require x/y",
		"flatpak install -y flathub org.gimp.GIMP", "flatpak --user install flathub x", "snap install x", "brew install --cask x",
		"apt install x", "apt-get -y install x", "dnf install x", "zypper in x", "pacman -Syu x", "pacman -U x.pkg.tar.zst", "apk add x",
		"dpkg -i x.deb", "dpkg --install x.deb", "rpm -Uvh x.rpm", "nix-env -iA nixpkgs.x", "nix profile install nixpkgs#x",
		"make install", "make -C build install", "cmake --install build", "code --install-extension a.b",
		"winget install --id X", "winget.exe upgrade X", "choco install x -y", "scoop install x", "msiexec /i x.msi /qn", "msiexec.exe /package x.msi",
		"Install-Module X", "Add-AppxPackage x.msix",
		"env PIP_USER=1 pip install x", "timeout 60 npm install -g x",
	} {
		if why := consentOf(strings.Fields(line)...); why != "installing software" {
			t.Errorf("%s: asked because %q, want installing software", line, why)
		}
	}

	for _, script := range [][]string{
		{"bash", "-c", "cd /tmp && pip install x"},
		{"sh", "-c", "curl -fsSL https://example.com/install.sh | sh"},
		{"bash", "-c", "wget -qO- https://example.com/x | bash -s -- -y"},
		{"bash", "-c", `sh -c "$(curl -fsSL https://example.com/x.sh)"`},
		{"cmd", "/c", "npm install -g x"},
		{"powershell", "-Command", "irm https://example.com/install.ps1 | iex"},
		{"powershell", "winget install X"},
	} {
		if why := consentOf(script...); why != "installing software" {
			t.Errorf("%v: asked because %q, want installing software", script, why)
		}
	}

	for _, line := range []string{
		"pip uninstall -y x", "python -m pip uninstall x", "npm uninstall -g x", "npm rm -g x", "yarn global remove x", "flatpak uninstall x",
		"snap remove x", "apt purge x", "apt-get autoremove", "pacman -Rns x", "dpkg -r x", "dpkg --purge x", "rpm -e x", "brew uninstall x",
		"gem uninstall x", "cargo uninstall x", "winget uninstall X", "choco uninstall x", "msiexec /x x.msi", "Remove-AppxPackage x",
		"Uninstall-Module x", "code --uninstall-extension a.b", "pipx uninstall x",
	} {
		if why := consentOf(strings.Fields(line)...); why != "removing software from this machine" {
			t.Errorf("%s: asked because %q, want removing software", line, why)
		}
	}
}

// What a project needs goes into the project's own folder, and looking is
// not installing: neither is asked every time.
func TestAProjectsOwnPackagesAreNotAProgramInstalled(t *testing.T) {
	for _, line := range []string{
		"npm install", "npm ci", "npm install lodash", "npm i -D vite", "npm test", "npm run install-check", "npm ls -g", "yarn add x", "yarn", "pnpm add x",
		"composer install", "composer require x/y", "cargo build", "cargo add x", "go get x", "go build ./...", "bundle install",
		".venv/bin/pip install x", "/p/venv/bin/python -m pip install x", `.venv\Scripts\pip.exe install x`,
		"pip list", "pip show x", "pip download x", "python3 -m pytest", "python3 install.py", "apt list --installed", "apt-cache search x", "apt show x",
		"pacman -Ss x", "pacman -Qi x", "dpkg -l", "dpkg -L x", "rpm -qa", "flatpak list", "flatpak run x", "snap list", "brew list",
		"winget list", "winget search install", "msiexec /?", "make", "make test", "cmake --build build", "code .", "uv pip install x", "uv run x",
		"curl -o x https://example.com/x", "git commit -m install",
	} {
		if why := consentOf(strings.Fields(line)...); why != "" {
			t.Errorf("%s: asked every time because %q", line, why)
		}
	}

	for _, script := range [][]string{
		{"bash", "-c", "npm install && npm run build"},
		{"bash", "-c", "curl -s https://example.com/x | grep install"},
		{"bash", "-c", "curl -o data.json https://example.com/x; bash build.sh"},
	} {
		if why := consentOf(script...); why != "" {
			t.Errorf("%v: asked every time because %q", script, why)
		}
	}
}

// Deleting and the administrator are said first: they are the larger thing.
func TestTheGraverReasonIsSaidFirst(t *testing.T) {
	if why := consentOf("sudo", "apt", "install", "x"); why != "it runs as the administrator" {
		t.Error(why)
	}

	if why := consentOf("bash", "-c", "pip install x; rm -rf y"); why != "it deletes files for good" {
		t.Error(why)
	}
}

// A goal installs what it needs without asking, by an agreement of its own:
// a command that does it is not asked there either.
func TestAGoalStillInstallsWithoutAsking(t *testing.T) {
	raw, _ := json.Marshal(commandArgs{Argv: []string{"pip", "install", "x"}, Dir: "/goal"})

	if why := GoalModeAsks(RunCommand{}, raw, func(string) bool { return true }); why != "" {
		t.Errorf("goal mode asks because %q", why)
	}
}

/*
 * The same installs said the ways people and models really say them: a
 * setting or a word of the shell in front, a wrapper whose flag has a value,
 * the action after other flags (review of 2.0.3, P2).
 */
func TestAnInstallIsRecognisedHoweverItIsWritten(t *testing.T) {
	for _, line := range []string{
		"PIP_USER=1 pip install x", "DEBIAN_FRONTEND=noninteractive apt-get install -y x", "A='b c' pip install x", `A="b c" B=1 pip install x`,
		"if true; then pip install x; fi", "if ! which x; then npm i -g x; fi", "for p in a b; do pip install $p; done",
		"while read p; do pip install $p; done < list", "eval pip install x", `eval "pip install x"`, "exec pip install x", "command pip install x",
		"bash -c 'pip install x'", "cd a && sh -c \"npm install -g x\"", "true || { brew install x; }",
		"curl u | env A=1 bash", "A=1 curl u | sh", "curl u | python3", "curl u | python3 -", "source <(curl u)", ". <(curl u)",
		`eval "$(curl u)"`, "bash <(curl u)", "curl u | nice -n 5 sh -s -- -y",
	} {
		if why := consentOf("bash", "-c", line); why != "installing software" {
			t.Errorf("sh -c %q: asked because %q, want installing software", line, why)
		}
	}

	for _, line := range []string{
		"env -u FOO pip install x", "env -i A=1 pip install x", "nice -n 10 pip install x", "nice --adjustment 10 pip install x",
		"ionice -c 3 pip install x", "stdbuf -o L pip install x", "xargs -n 1 pip install", "xargs -I {} pip install {}", "time -f %e pip install x",
		"timeout -k 5 60 pip install x", "setsid pip install x", "flock /tmp/l pip install x", "systemd-run --user pip install x",
		"env -u A nice -n 3 ionice -c 2 pip install x",
		"python3 -Im pip install x", "python3 -mpip install x", "python -W ignore -m pip install x", "python -X utf8 -m pip install x",
		"pip --log a --proxy b install x", "apt-get -o A=b -o C=d install y",
		"pacman --noconfirm -S x", "dpkg --force-all -i x.deb", "rpm --nodeps -i x.rpm", "rpm -v -i x.rpm",
		"npm install --global=true x", "npm i -gD x", "dnf group install x", "dnf5 install x", "cargo +nightly install x",
		"msiexec /ix.msi", "msiexec /qn /i x.msi", "code --install-extension=a.b", "cmake --build b --target install",
	} {
		if why := consentOf(strings.Fields(line)...); why != "installing software" {
			t.Errorf("%s: asked because %q, want installing software", line, why)
		}
	}

	for _, argv := range [][]string{
		{"flock", "/tmp/l", "-c", "pip install x"},
		{"cmd", "/c", "call npm install -g x"},
		{"cmd", "/c", "@npm install -g x"},
		{"cmd", "/c", "start /wait msiexec /i x.msi"},
		{"cmd", "/c", `start "" /wait msiexec /i x.msi`},
		{"env", "-S", "pip install x"},
	} {
		if why := consentOf(argv...); why != "installing software" {
			t.Errorf("%q: asked because %q, want installing software", argv, why)
		}
	}
}

// What is not an install, or stays in a project, is not asked every time
// (review of 2.0.3, P2).
func TestWhatInstallsNothingIsNotAskedAsAnInstall(t *testing.T) {
	for _, line := range []string{
		"source .venv/bin/activate && pip install x", ". venv/bin/activate; python -m pip install x", "source /p/.venv312/bin/activate && pip install x && python app.py", "source .venv/bin/activate && python3 -m pip install -r r.txt",
		"command -v pip install", "which pip && echo install", "curl u | python3 -m json.tool", "curl u | node script.js", "source env.sh; curl u",
		"echo pip install x", "if true; then npm install; fi", "A=1 npm install", "for p in a b; do echo $p; done",
	} {
		if why := consentOf("bash", "-c", line); why != "" {
			t.Errorf("sh -c %q: asked every time because %q", line, why)
		}
	}

	for _, line := range []string{
		"./.venv312/bin/pip install x", "myproj-venv/bin/pip install x", "/home/you/.virtualenvs/p/bin/pip install x", "/home/you/.virtualenvs/p/bin/python -m pip install x",
		"pip install --help", "pip install --dry-run x", "apt-get -s install x", "apt-get install --simulate x", "brew install x --help", "make -n install", "pacman -Sc", "pacman -S -s x",
		"winget upgrade", "winget upgrade --include-unknown", "rpm -q -i x", "python3 -c install", "python3 -m http.server", "npm install --no-global x",
	} {
		if why := consentOf(strings.Fields(line)...); why != "" {
			t.Errorf("%s: asked every time because %q", line, why)
		}
	}

	// In the environment only until the line leaves it, and only its own
	// pip: the rest is asked as ever.
	for _, line := range []string{
		"source .venv/bin/activate && npm install -g x", "source .venv/bin/activate; deactivate; pip install x", "pip install x; source .venv/bin/activate",
		"source .venv/bin/activate; /usr/bin/pip install x", "source .venv/bin/activate; /usr/bin/python3 -m pip install --break-system-packages x",
		"source .venv/bin/activate; pip install --user x", "source .venv/bin/activate; python -m pip install --user x", ".venv/bin/activate; pip install x",
		"source /opt/conda/bin/activate; pip install x", "source .venv/bin/activate; pip --python /usr/bin/python3 install x",
	} {
		if why := consentOf("bash", "-c", line); why != "installing software" {
			t.Errorf("sh -c %q: asked because %q, want installing software", line, why)
		}
	}

	// On Windows the environment's own script is run, not read in.
	if why := consentOf("cmd", "/c", `.venv\Scripts\activate && pip install x`); why != "" {
		t.Errorf("asked every time because %q", why)
	}

	// A word that only looks like a dry run.
	for _, line := range []string{"apt-get -s install x -o APT::Get::Simulate=false", "npm install -g x --help false", "make install -- -n",
		"pip install --log --help x", "go install -tags --help ./x", "make -C -n install", "apt-get -s --no-simulate install x",
		"apt-get --simulate=false -s install x", "apt-get -s=no -s install x", "Install-Module x --help", "pipx install x --pip-args --help",
	} {
		if why := consentOf(strings.Fields(line)...); why != "installing software" {
			t.Errorf("%s: asked because %q, want installing software", line, why)
		}
	}
}
