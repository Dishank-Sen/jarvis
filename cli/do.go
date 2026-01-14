package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"my-personal-assistant/cli/match"
	"my-personal-assistant/cli/runner"
	"my-personal-assistant/types"
	"my-personal-assistant/utils/logger"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	"google.golang.org/genai"
)

func init(){
	Register("do", Do)
}

func Do() *cobra.Command{
	cmd := &cobra.Command{
		Use: "do",
		Short: "does the specific task",
		RunE: initRunE,
	}

	cmd.Flags().StringP("task", "t", "", "does this task")
	return cmd
}

func initRunE(cmd *cobra.Command, args []string) error{
	ctx := cmd.Context()
	maxI := 6
	if v := strings.TrimSpace(os.Getenv("MAX_ITERATIONS")); v != "" {
		mi, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid MAX_ITERATIONS: %v", err)
		}
		if mi > 0 {
			maxI = mi
		}
	}
	task, err := cmd.Flags().GetString("task")
	if err != nil{
		return err
	}

	task = strings.TrimSpace(task)
	if task == "" {
		return fmt.Errorf("task is required: use -t \"...\"")
	}

	dirs, err := getDir()
	if err != nil {
		return err
	}
	intent := inferIntent(task)
	logger.Debug(intent)

	if intent == "open_project" {
		d, ok := match.FindBestDirMatch(task, dirs)
		if ok {
			fullPath := "/media/dishank/backup/" + d

			// Open in VSCode
			openCmd := types.LLMCommand{
				Purpose:    "Open project",
				Cmd:        fmt.Sprintf("code %q", fullPath),
				Shell:      "bash",
				Cwd:        "/media/dishank/backup",
				RiskLevel:  "low",
				SafeReason: "Opens IDE only",
			}

			res := runner.PerformOperations([]types.LLMCommand{openCmd}, getSafetyPolicy())

			// Print result
			if len(res) > 0 && res[0].ExitCode == 0 {
				fmt.Printf("Opened in VS Code: %s\n", fullPath)
				return nil
			}
			if len(res) > 0 {
				return fmt.Errorf("failed to open VS Code: %s", res[0].Stderr)
			}
		}
		logger.Debug(d)
		// If project not found locally, THEN use LLM
	}

	if intent == "web_research" {
		url := googleSearchURL(task)

		openCmd := types.LLMCommand{
			Purpose:    "Open browser and search",
			Cmd:        fmt.Sprintf("xdg-open %q", url),
			Shell:      "bash",
			Cwd:        "/media/dishank/backup",
			RiskLevel:  "low",
			SafeReason: "Opens a browser URL only (http/https)",
		}

		res := runner.PerformOperations([]types.LLMCommand{openCmd}, getSafetyPolicy())
		if len(res) > 0 && res[0].ExitCode == 0 {
			fmt.Println("Opened browser search:", url)
			return nil
		}
		if len(res) > 0 {
			return fmt.Errorf("failed to open browser: %s", res[0].Stderr)
		}
		return fmt.Errorf("failed to open browser search")
	}
	var followup types.FollowupPayload
	hasFollowup := false
	for i := 1; i <= maxI; i++{
		logger.Info(fmt.Sprintf("Iteration %d/%d", i, maxI))
		if !hasFollowup {
			followup = types.FollowupPayload{}
		}
		prompt, err := getPrompt(task, followup)
		if err != nil{
			return err
		}

		res, err := callLLM(ctx, prompt)
		if err != nil{
			return err
		}

		if len(res.Commands) == 0 && res.NeedFollowup {
			logger.Error("LLM returned need_followup=true but no commands. Stopping.")
			fmt.Println(res.FinalAnswer)
			return nil
		}

		// Execute the proposed commands safely (every iteration)
		execRes := runner.PerformOperations(res.Commands, getSafetyPolicy())

		// Log command statuses
		okCount := 0
		failCount := 0
		blockCount := 0
		emptyCount := 0

		for _, r := range execRes {
			st := status(&r)
			switch st {
			case StatusOK:
				okCount++
			case StatusFailed:
				failCount++
			case StatusBlocked:
				blockCount++
			case StatusEmpty:
				emptyCount++
			}

			// Minimal readable logs (avoid dumping huge output)
			logger.Info(fmt.Sprintf("cmd=%q cwd=%q exit=%d status=%s",
				r.Cmd, r.Cwd, r.ExitCode, st,
			))

			if st == StatusFailed && strings.TrimSpace(r.Stderr) != "" {
				logger.Error("stderr: " + shortText(r.Stderr, 400))
			}
		}

		logger.Info(fmt.Sprintf("results: ok=%d failed=%d blocked=%d empty=%d",
			okCount, failCount, blockCount, emptyCount,
		))

		// Build followup payload for next turn
		followup = types.FollowupPayload{
			PreviousPhase:    res.Phase,
			ExecutedCommands: execRes,
		}
		hasFollowup = true

		// Stop condition:
		// - LLM says it is done/found
		// - or everything got blocked/failed repeatedly (optional heuristic)
		if !res.NeedFollowup || res.StopReason == "found" {
			// Print final answer
			fmt.Println(res.FinalAnswer)

			// Optional: if you want to also show suggested next commands to the user
			// (Personally I wouldn't auto-run install scripts.)
			return nil
		}
	}
	
	return nil
}

func googleSearchURL(query string) string {
	q := strings.TrimSpace(query)
	q = strings.ReplaceAll(q, " ", "+")
	return "https://www.google.com/search?q=" + q
}


func shortText(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + " ...[truncated]"
}

func callLLM(ctx context.Context, prompt string) (types.LLMResponseV2, error){
	apikey := os.Getenv("GEMINI_API_KEY")
	if apikey == ""{
		return types.LLMResponseV2{}, fmt.Errorf("no llm key set")
	}

	clientCfg := &genai.ClientConfig{
		APIKey: apikey,
	}

    client, err := genai.NewClient(ctx, clientCfg)
    if err != nil {
        return types.LLMResponseV2{}, err
    }

    result, err := client.Models.GenerateContent(
        ctx,
        "gemini-3-flash-preview",
        genai.Text(prompt),
        nil,
    )
    if err != nil {
        return types.LLMResponseV2{}, err
    }
	
	var res types.LLMResponseV2
	if err := json.Unmarshal([]byte(result.Text()), &res); err != nil{
		return types.LLMResponseV2{}, err
	}

	return res, nil
} 

func getDir() ([]string, error){
	cmd := exec.Command("ls", "/media/dishank/backup", "-m")
	outbyte, err := cmd.CombinedOutput()
	out := strings.TrimSpace(string(outbyte))

	if err != nil{
		return []string{}, err
	}

	parts := strings.Split(out, ",")
	dir := make([]string, 0, len(parts))
	for _, p := range parts {
		s := strings.TrimSpace(p)
		if s != "" {
			dir = append(dir, s)
		}
	}
	return dir, nil
}

func getEnvironment() types.Environment{
	return types.Environment{
		OS: "linux-ubuntu",
		Shell: "bash",
		Editors: []string{"VS-code"},
		Browsers: []string{"chrome"},
		Languages: []string{"Go", "C++", "Javascript", "Typescript"},
		Tools: []string{"git", "docker", "node", "npm", "go"},
		Notes: []string{"Laptop: LOQ-15IAX9"},
		AppVersions: map[string]string{"git": "2.43.0", "docker": "29.1.3, build f52814d", "node": "v22.21.0", "npm": "10.9.4", "go": "go1.25.0 linux/amd64"},
	}
}

func getOutputSpec() types.OutputSpec{
	return types.OutputSpec{
		ReturnJSONOnly: true,
		SchemaName:     "command_plan_v1",
		Contract: types.OutputContract{
			Description: "Return ONLY valid JSON matching this shape. No extra keys.",
			Response:    types.LLMResponseV2{},
		},
		Example: types.OutputExample{
			Response: types.LLMResponseV2{
				Summary: "Found backend folder and run command.",
				Commands: []types.LLMCommand{
					{
						Purpose:        "List files in candidate directory",
						Cmd:            "ls -la",
						Shell:          "bash",
						Cwd:            "/home/dishank/projects/codeFlow",
						ExpectedOutput: "Shows package.json/go.mod and README",
						RiskLevel:      "low",
						SafeReason:     "Read-only listing command",
					},
				},
				FinalAnswer: "Run `npm i` then `npm run dev` from codeFlow.",
				Warnings:    []string{"No write/delete commands included."},
			},
		},
	}
}

func getSafetyPolicy() types.SafetyPolicy {
	return types.SafetyPolicy{
		Mode: "strict",

		// Allow safe utilities + UI openers
		AllowedCommands: []string{
			"pwd", "ls", "find", "cat", "head", "tail", "grep", "rg",
			"code",

			// browser / openers (GUI)
			"xdg-open", "gio", "google-chrome", "chromium", "firefox",
		},

		AllowedShell: []string{"bash", "sh"},

		// Hard block obviously dangerous/system-modifying commands
		DenyPatterns: []string{
			`(?i)\brm\b`,
			`(?i)\bsudo\b`,
			`(?i)\bchmod\b`,
			`(?i)\bchown\b`,
			`(?i)\bmkfs\b`,
			`(?i)\bdd\b`,
			`(?i)\bmount\b`,
			`(?i)\bumount\b`,
			`(?i)\bshutdown\b`,
			`(?i)\breboot\b`,
			`(?i)\bpoweroff\b`,
			`(?i)\bkill\b`,
			`(?i)\bkillall\b`,
			`(?i)\bsystemctl\b`,
			`(?i)\bservice\b`,
			`(?i)\biptables\b`,
			`(?i)\bufw\b`,

			// Block network download/exfil tools
			`(?i)\bcurl\b`,
			`(?i)\bwget\b`,
			`(?i)\bnc\b`,
			`(?i)\bnetcat\b`,
			`(?i)\bssh\b`,
			`(?i)\bscp\b`,
			`(?i)\bsftp\b`,

			// Block dangerous redirection
			`>\s*/`,
		},

		MaxCommandLength: 300,
		MaxOutputBytes:   20000,

		NoNetwork: true, // ✅ keep true (still allows browser open)
		NoSudo:    true,

		ReadOnlyPreferred: true,
	}
}



func getInstructions() types.Instruction{
	return types.Instruction{
		Role: "You are a codebase navigator and assistant. You must propose safe commands to inspect the repository and then produce an actionable answer.",
		Goals: []string{"Identify the correct project directory",
      	"Find the run/start command",
      	"Return output in the required JSON schema"},
		Steps: []string{"Only use safe, read-only commands",
      	"Propose commands in order (1-6 max)",
      	"Each command must mention purpose + expected output"},
		Constraints: []string{"Return JSON only",
      	"Do not include any command that modifies files",
      	"No network commands",
		"Never use '&' background operator"},
	}
}

func getRecentActivity() types.RecentActivity{
	byteData, err := os.ReadFile("/media/dishank/backup/assistant/metadata/recentActivity.json")
	if err != nil{
		logger.Error(err.Error())
		return types.RecentActivity{}
	}

	if len(byteData) == 0{
		return types.RecentActivity{}
	}

	var ra types.RecentActivity
	if err := json.Unmarshal(byteData, &ra); err != nil{
		logger.Error(err.Error())
		return types.RecentActivity{}
	}

	return ra
}

func getPrompt(task string, followup types.FollowupPayload) (string, error){
	dir, err := getDir()
	if err != nil{
		return "", err
	}
	p := types.Prompt{
		WDir: "/media/dishank/backup",
		Dir: dir,
		UserTask: strings.TrimSpace(task),

		Instruction: getInstructions(),
		Policy: getSafetyPolicy(),
		OutputSpec: getOutputSpec(),

		Environment: getEnvironment(),

		RecentActivity: getRecentActivity(),

		FollowupPayload: followup,
	}

	byteData, err := json.MarshalIndent(&p, "", "  ")
	if err != nil{
		return "", err
	}
	return string(byteData), nil
}

type ExecStatus string

const (
	StatusOK      ExecStatus = "ok"
	StatusFailed  ExecStatus = "failed"
	StatusEmpty   ExecStatus = "empty"
	StatusBlocked ExecStatus = "blocked"
)

func status(r *types.ExecResult) ExecStatus {
	if r.ExitCode == 126 { // example: you used this for "blocked by policy"
		return StatusBlocked
	}
	if r.ExitCode != 0 {
		return StatusFailed
	}
	if strings.TrimSpace(r.Stdout) == "" && strings.TrimSpace(r.Stderr) == "" {
		return StatusEmpty
	}
	return StatusOK
}

func getFollowup(res types.LLMResponseV2) types.FollowupPayload{
	execRes := runner.PerformOperations(res.Commands, getSafetyPolicy())
	return types.FollowupPayload{
		PreviousPhase: res.Phase,
		ExecutedCommands: execRes,
	}
}

func inferIntent(task string) string {
	t := strings.ToLower(strings.TrimSpace(task))

	// web research intent
	if strings.Contains(t, "research") ||
		strings.Contains(t, "search") ||
		strings.Contains(t, "look up") ||
		strings.Contains(t, "google") ||
		strings.Contains(t, "learn about") {
		return "web_research"
	}

	// open browser intent
	if strings.Contains(t, "open browser") ||
		strings.Contains(t, "open chrome") ||
		strings.Contains(t, "open firefox") ||
		strings.Contains(t, "open chromium") {
		return "open_browser"
	}

	// open project intent
	if strings.Contains(t, "open") ||
		strings.Contains(t, "work on") ||
		strings.Contains(t, "continue") ||
		strings.Contains(t, "resume") ||
		strings.Contains(t, "start working") {
		return "open_project"
	}

	return "inspect"
}

