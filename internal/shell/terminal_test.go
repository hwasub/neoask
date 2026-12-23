package shell

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNeedsTerminal(t *testing.T) {
	for _, command := range []string{
		"vim a.txt", "sudo -u root nano /etc/hosts", "ls | less", "cd /tmp && htop", "EDITOR=vi crontab -e", "/usr/bin/top",
		"python3", "python3 -i", "bash", "psql -h db -U me app", "sqlite3 a.db", "ssh me@host", "ssh -p 22 -i key host",
		"docker run --rm -it alpine sh", "docker compose exec web sh", "kubectl -n x exec -ti pod -- sh", "kubectl -n x edit deploy web",
		"git commit", "git commit --amend", "git rebase -i HEAD~3", "git add -p", "npm init", "gh auth login", "make menuconfig",
		"nohup ./server > out.log &", "sleep 1 & wait",
	} {
		assert.True(t, NeedsTerminal(command), command)
	}
	for _, command := range []string{
		"ls -la", "echo vim", "grep less a.txt", "python3 a.py", "python3 -c 'print(1)'", "python3 --version", "bash a.sh", "bash -lc 'ls'",
		"psql -c 'select 1'", "sqlite3 a.db 'select 1'", "ssh host uptime", "ssh -N -L 1:h:1 host", "docker build -t app .", "docker ps", "docker run alpine ls",
		"kubectl get pods", "git commit -m x", "git commit -am x", "git log", "git status", "git push", "npm test", "npm init -y",
		"make build", "crontab -l", "sudo apt update", "man_page_tool", "a && b", "echo 'unterminated",
	} {
		assert.False(t, NeedsTerminal(command), command)
	}
}
