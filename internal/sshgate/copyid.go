package sshgate

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
)

var inlineSSHKeyRe = regexp.MustCompile(`(?m)((?:ssh-(?:ed25519|rsa|dss)|ecdsa-sha2-nistp(?:256|384|521)|sk-ssh-ed25519@openssh\.com|sk-ecdsa-sha2-nistp256@openssh\.com)\s+[A-Za-z0-9+/=]+(?:[ \t]+[^\r\n'"\\;]+)?)`)

// isSSHCopyIDCommand recognizes the remote shell payloads sent by OpenSSH's
// ssh-copy-id (and compatible tools) to append public keys to authorized_keys.
func isSSHCopyIDCommand(cmd string) bool {
	lower := strings.ToLower(cmd)
	return strings.Contains(lower, "authorized_keys") &&
		(strings.Contains(lower, ".ssh") || strings.Contains(lower, "cat >>") || strings.Contains(lower, "umask"))
}

// handleExec handles non-interactive SSH exec requests, including ssh-copy-id
// and lightweight key-management subcommands (add-key, list-keys, del-key).
func (s *Server) handleExec(ch ssh.Channel, auth AuthContext, command string) uint32 {
	if auth.PendingOTP {
		fmt.Fprintln(ch.Stderr(), "bdwmtimegate: two-step verification (TOTP) is required before exec/ssh-copy-id; retry with -o PreferredAuthentications=keyboard-interactive or add the key inside I -> K")
		return 1
	}
	if s.vault == nil {
		fmt.Fprintln(ch.Stderr(), "bdwmtimegate: encrypted vault is disabled; SSH public key storage is unavailable")
		return 1
	}
	sshUser := auth.SSHUser

	trimmed := strings.TrimSpace(command)
	if isSSHCopyIDCommand(trimmed) {
		return s.handleSSHCopyID(ch, sshUser, trimmed)
	}

	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return 0
	}
	switch fields[0] {
	case "add-key":
		return s.handleAddKeysFromStream(ch, sshUser, strings.TrimSpace(strings.TrimPrefix(trimmed, "add-key")))
	case "list-keys":
		keys, err := s.vault.ListAuthorizedKeys(sshUser)
		if err != nil {
			fmt.Fprintf(ch.Stderr(), "bdwmtimegate: %v\n", err)
			return 1
		}
		if len(keys) == 0 {
			fmt.Fprintln(ch, "(no SSH public keys registered)")
			return 0
		}
		for _, k := range keys {
			fmt.Fprintf(ch, "#%d  %s  %s  %s\n", k.ID, k.KeyType, k.Fingerprint, k.Comment)
		}
		return 0
	case "del-key":
		if len(fields) < 2 {
			fmt.Fprintln(ch.Stderr(), "usage: del-key <id|SHA256:fingerprint>")
			return 1
		}
		var id int64
		var fp string
		if n, err := strconv.ParseInt(fields[1], 10, 64); err == nil && n > 0 {
			id = n
		} else {
			fp = fields[1]
		}
		ok, err := s.vault.DeleteAuthorizedKey(sshUser, id, fp)
		if err != nil {
			fmt.Fprintf(ch.Stderr(), "bdwmtimegate: %v\n", err)
			return 1
		}
		if !ok {
			fmt.Fprintln(ch.Stderr(), "bdwmtimegate: key not found")
			return 1
		}
		fmt.Fprintln(ch, "key removed")
		return 0
	default:
		fmt.Fprintln(ch.Stderr(), "bdwmtimegate: supported exec commands: ssh-copy-id, add-key, list-keys, del-key <id|fingerprint>")
		return 1
	}
}

func (s *Server) handleSSHCopyID(ch ssh.Channel, sshUser, cmd string) uint32 {
	var candidates []string
	for _, m := range inlineSSHKeyRe.FindAllString(cmd, -1) {
		candidates = append(candidates, m)
	}
	// OpenSSH ssh-copy-id streams keys on stdin and sends EOF when finished.
	stdinBytes, _ := io.ReadAll(io.LimitReader(ch, 64*1024))
	sc := bufio.NewScanner(strings.NewReader(string(stdinBytes)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line != "" && !strings.HasPrefix(line, "#") {
			candidates = append(candidates, line)
		}
	}
	return s.installKeyCandidates(ch, sshUser, candidates)
}

func (s *Server) handleAddKeysFromStream(ch ssh.Channel, sshUser, inline string) uint32 {
	var candidates []string
	if inline != "" {
		candidates = append(candidates, inline)
	} else {
		raw, _ := io.ReadAll(io.LimitReader(ch, 64*1024))
		sc := bufio.NewScanner(strings.NewReader(string(raw)))
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line != "" && !strings.HasPrefix(line, "#") {
				candidates = append(candidates, line)
			}
		}
	}
	return s.installKeyCandidates(ch, sshUser, candidates)
}

func (s *Server) installKeyCandidates(ch ssh.Channel, sshUser string, candidates []string) uint32 {
	added := 0
	existing := 0
	for _, line := range candidates {
		_, isNew, err := s.vault.AddAuthorizedKey(sshUser, line)
		if err != nil {
			continue
		}
		if isNew {
			added++
		} else {
			existing++
		}
	}
	if added == 0 && existing == 0 {
		fmt.Fprintln(ch.Stderr(), "bdwmtimegate: no valid SSH public keys found in input")
		return 1
	}
	fmt.Fprintf(ch, "bdwmtimegate: installed %d key(s) (%d already present) for %s\n", added, existing, sshUser)
	return 0
}
