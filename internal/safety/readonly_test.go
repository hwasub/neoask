package safety

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIsReadOnlyInspection(t *testing.T) {
	allowed := []string{
		"ls -la /tmp", "git status --short", "git log --oneline -5", "git diff --stat", "git branch --list", "git remote -v",
		"git config --get user.name", "docker ps -a", "docker compose ps", "kubectl get pods", "systemctl status nginx",
		"date +%F", "ip addr show", "ip -br a", "sort a.txt", "tar tzf a.tgz", "find . -name *.go", "rg TODO", "sw_vers",
		"node --version", "go env GOPATH", "ffprobe -hide_banner a.mp4", "sysctl -n hw.ncpu", "crontab -l", "ss -tlnp", "ps aux", "ps -ef",
	}
	denied := []string{
		"curl https://x.test", "wget x.test", "rm a", "touch a", "tee a", "env", "printenv TOKEN", "bash a.sh", "python3 a.py",
		"awk 1 a", "sed -n 1p a", "sort -o a b", "sort -uoa b", "sort --out=a b", "uniq a b", "date -s 2020-01-01", "date 01010000", "hostname new",
		"sysctl -w a=1", "sysctl a=1", "ip link set eth0 down", "ip -b file a", "ip netns exec x ls", "ss -K dst 1.1.1.1", "git push", "git fetch",
		"git checkout main", "git grep -Ovim x", "git diff --output=a", "git -C /x status", "git config user.name x", "git tag v1", "git stash",
		"git remote add a b", "docker rm a", "docker run a", "docker -H x ps", "docker logs -f a", "kubectl delete pod a", "kubectl get secrets", "systemctl stop nginx",
		"cat .env", "cat /home/u/.ssh/id_rsa", "cat /etc/shadow", "cat /proc/self/environ", "grep x /a/server.pem", "./ls", "/tmp/ls", "find . -delete", "rg --pre x a",
		"fd -x rm", "tree -o a", "tar xf a.tar", "tar -tf a.tar --to-command=x", "unzip a.zip", "go env -w A=b", "journalctl --vacuum-size=1M", "dmesg -C", "nmap x", "ps auxe",
	}
	check := func(command string) bool {
		argv := strings.Fields(command)
		return len(argv) > 0 && IsReadOnlyInspection(argv[0], argv[1:])
	}
	for _, command := range allowed {
		require.True(t, check(command), command)
	}
	for _, command := range denied {
		require.False(t, check(command), command)
	}
	require.False(t, IsReadOnlyInspection("", nil))
}
