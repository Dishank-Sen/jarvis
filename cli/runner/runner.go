package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"my-personal-assistant/types"
	"net/url"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

func PerformOperations(cmds []types.LLMCommand, policy types.SafetyPolicy) []types.ExecResult {
	results := make([]types.ExecResult, 0, len(cmds))

	for _, c := range cmds {
		res := runOneCommand(c, policy)
		results = append(results, res)
	}

	return results
}

func runOneCommand(c types.LLMCommand, policy types.SafetyPolicy) types.ExecResult {
	// 1) Validate command
	if err := ValidateCommand(c.Cmd, policy); err != nil {
		return types.ExecResult{
			Cmd:      c.Cmd,
			Cwd:      c.Cwd,
			ExitCode: 126, // common "blocked/permission" style code
			Stderr:   "blocked by safety policy: " + err.Error(),
			Blocked:  true,
		}
	}

	// 2) Execute with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()

	// NOTE: safest is to execute with "bash -lc <cmd>"
	// but since LLM gives shell="bash", we respect it.
	shell := strings.ToLower(strings.TrimSpace(c.Shell))
	if shell == "" {
		shell = "bash"
	}

	var execCmd *exec.Cmd
	switch shell {
	case "bash":
		execCmd = exec.CommandContext(ctx, "bash", "-lc", c.Cmd)
	case "sh":
		execCmd = exec.CommandContext(ctx, "sh", "-lc", c.Cmd)
	case "zsh":
		execCmd = exec.CommandContext(ctx, "zsh", "-lc", c.Cmd)
	case "powershell":
		execCmd = exec.CommandContext(ctx, "powershell", "-NoProfile", "-Command", c.Cmd)
	default:
		return types.ExecResult{
			Cmd:      c.Cmd,
			Cwd:      c.Cwd,
			ExitCode: 126,
			Stderr:   "blocked: unsupported shell: " + shell,
			Blocked:  true,
		}
	}

	if c.Cwd != "" {
		execCmd.Dir = c.Cwd
	}

	var stdout, stderr bytes.Buffer
	execCmd.Stdout = &stdout
	execCmd.Stderr = &stderr

	err := execCmd.Run()

	outStr := limitSize(stdout.String(), policy.MaxOutputBytes)
	errStr := limitSize(stderr.String(), policy.MaxOutputBytes)

	exitCode := 0
	errMsg := ""
	if err != nil {
		errMsg = err.Error()
		exitCode = exitCodeFromErr(err)
	}

	// timeout case
	if ctx.Err() == context.DeadlineExceeded {
		exitCode = 124
		errStr = errStr + "\nTIMEOUT: command exceeded time limit"
	}

	return types.ExecResult{
		Cmd:      c.Cmd,
		Cwd:      c.Cwd,
		ExitCode: exitCode,
		Stdout:   outStr,
		Stderr:   errStr,
		Error:    errMsg,
		Blocked:  false,
	}
}

// Cut output to avoid huge prompt sizes
func limitSize(s string, max int) string {
	if max <= 0 {
		return s
	}
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n...[truncated]..."
}

func exitCodeFromErr(err error) int {
	// exec.ExitError contains exit code
	var ee *exec.ExitError
	if ok := errors.As(err, &ee); ok {
		return ee.ExitCode()
	}
	// generic failure
	return 1
}

// ValidateCommand enforces a strict safety policy:
// - Must be non-empty and not too long
// - Blocks shell chaining and redirection: ; && || | > >> < $( ) `
// - First token must be in AllowedCommands allow-list (if provided)
// - Rejects if matches any deny regex pattern
func ValidateCommand(cmd string, policy types.SafetyPolicy) error {
	c := strings.TrimSpace(cmd)
	if c == "" {
		return fmt.Errorf("empty command")
	}

	// length limit
	if policy.MaxCommandLength > 0 && len(c) > policy.MaxCommandLength {
		return fmt.Errorf("command too long (%d > %d)", len(c), policy.MaxCommandLength)
	}

	// Block dangerous shell metacharacters (chaining, redirection, substitution, pipes)
	// Keep strict by default.
	badTokens := []string{
		";", "&&", "||", "|", ">", ">>", "<",
		"$(", "`", "\n", "\r", "&",
	}
	for _, t := range badTokens {
		if strings.Contains(c, t) {
			return fmt.Errorf("blocked token detected: %q", t)
		}
	}

	// deny patterns (regex)
	for _, pat := range policy.DenyPatterns {
		if strings.TrimSpace(pat) == "" {
			continue
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			return fmt.Errorf("invalid deny pattern %q: %v", pat, err)
		}
		if re.MatchString(c) {
			return fmt.Errorf("blocked by deny pattern: %q", pat)
		}
	}

	// Parse first token and check allow-list
	first := firstToken(c)
	if first == "" {
		return fmt.Errorf("cannot parse command token")
	}

	base := lastPathElem(first)

	if len(policy.AllowedCommands) > 0 {
		allowed := make(map[string]struct{}, len(policy.AllowedCommands))
		for _, a := range policy.AllowedCommands {
			a = strings.TrimSpace(a)
			if a != "" {
				allowed[a] = struct{}{}
			}
		}
		if _, ok := allowed[first]; !ok {
			if _, ok2 := allowed[base]; !ok2 {
				return fmt.Errorf("command %q not in allowed_commands", base)
			}
		}
	}

	// ✅ Special rule: allow opening browser ONLY for http(s) urls
	if isBrowserOpenCommand(base) {
		u, err := extractURLArg(c)
		if err != nil {
			return err
		}
		if u == "" {
			return fmt.Errorf("browser/open command must include an http(s) URL")
		}

		parsed, err := url.Parse(u)
		if err != nil {
			return fmt.Errorf("invalid URL: %v", err)
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return fmt.Errorf("only http(s) URLs are allowed (got %q)", parsed.Scheme)
		}

		// Block file://, chrome://, about:, etc
		if strings.EqualFold(parsed.Scheme, "file") {
			return fmt.Errorf("file:// URLs are not allowed")
		}
	}

	// ✅ Special rule: allow `code <path>` and restrict to normal paths
	if base == "code" {
		// block opening random "URL-like" stuff in code
		if strings.Contains(strings.ToLower(c), "://") {
			return fmt.Errorf("VS Code open only supports local paths")
		}
		// optional: block weird traversal patterns
		if strings.Contains(c, "..") {
			return fmt.Errorf("path traversal '..' not allowed")
		}
	}

	return nil
}

// Treat these as browser/open commands.
// xdg-open can open anything (file://, /etc/passwd), so we restrict to http(s).
func isBrowserOpenCommand(cmd string) bool {
	switch cmd {
	case "xdg-open", "google-chrome", "chromium", "firefox":
		return true
	default:
		return false
	}
}

// Extract the first argument that looks like a URL (after the command name).
// Supports quoted and unquoted.
func extractURLArg(fullCmd string) (string, error) {
	// naive split on whitespace (ok because we only need URL-like token)
	parts := strings.Fields(fullCmd)
	if len(parts) < 2 {
		return "", nil
	}

	// scan args (chrome may include flags like --new-tab)
	for _, p := range parts[1:] {
		p = strings.TrimSpace(p)
		p = strings.Trim(p, `"'`)
		if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
			return p, nil
		}
	}

	return "", nil
}

// firstToken returns the first token separated by spaces/tabs.
func firstToken(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// split by whitespace manually to avoid fields collapsing quotes complexity
	for i, r := range s {
		if r == ' ' || r == '\t' {
			return s[:i]
		}
	}
	return s
}

// lastPathElem returns last element of a path-like token.
func lastPathElem(tok string) string {
	tok = strings.TrimSpace(tok)
	if tok == "" {
		return ""
	}
	// remove quotes if present
	tok = strings.Trim(tok, `"'`)

	// Windows path support too
	tok = strings.ReplaceAll(tok, `\`, `/`)

	if idx := strings.LastIndex(tok, "/"); idx >= 0 && idx < len(tok)-1 {
		return tok[idx+1:]
	}
	return tok
}
