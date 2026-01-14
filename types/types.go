package types

import "time"

type Prompt struct {
	// Context
	WDir      string   `json:"working_directory"`
	Dir       []string `json:"directories"`
	UserTask  string   `json:"user_task"`
	// Instruction + Safety + Output contract
	Instruction Instruction `json:"instruction"`
	Policy      SafetyPolicy `json:"safety_policy"`
	OutputSpec  OutputSpec  `json:"output_spec"`

	// Environment metadata (apps you use + versions if possible)
	Environment Environment `json:"environment"`

	RecentActivity RecentActivity `json:"recent_activity"`

	FollowupPayload FollowupPayload `json:"followup_payload"`
}

// ---------- Instruction ----------

type Instruction struct {
	Role        string   `json:"role"`         // e.g. "You are a shell assistant..."
	Goals       []string `json:"goals"`        // bullet list of goals
	Steps       []string `json:"steps"`        // must-follow plan
	Constraints []string `json:"constraints"`  // e.g. "Return JSON only"
}

// ---------- Safety ----------

type SafetyPolicy struct {
	Mode               string   `json:"mode"` // "strict"
	AllowedCommands     []string `json:"allowed_commands"`
	AllowedShell        []string `json:"allowed_shell"` // "bash", "sh", "powershell" etc
	DenyPatterns        []string `json:"deny_patterns"`
	MaxCommandLength    int      `json:"max_command_length"`
	MaxOutputBytes      int      `json:"max_output_bytes"`
	NoNetwork           bool     `json:"no_network"`
	NoSudo              bool     `json:"no_sudo"`
	ReadOnlyPreferred   bool     `json:"read_only_preferred"`
}

// ---------- Output contract ----------

type OutputSpec struct {
	ReturnJSONOnly bool   `json:"return_json_only"`
	SchemaName     string `json:"schema_name"`

	// Instead of JSON Schema, define the exact "shape" of output you expect.
	// This is a human-readable contract for the LLM.
	Contract OutputContract `json:"contract"`

	// Optional: include a minimal example output (helps a LOT)
	Example OutputExample `json:"example"`
}

type OutputContract struct {
	Description string        `json:"description"` // what the output represents
	Response    LLMResponseV2 `json:"response_shape"`
}

type LLMCommand struct {
	Purpose        string `json:"purpose"`
	Cmd            string `json:"cmd"`
	Shell          string `json:"shell"` // bash|sh|zsh|powershell
	Cwd            string `json:"cwd"`
	ExpectedOutput string `json:"expected_output"`
	RiskLevel      string `json:"risk_level"` // low|medium
	SafeReason     string `json:"safe_reason"`
}

type OutputExample struct {
	Response LLMResponseV2 `json:"response"`
}

// ---------- Environment metadata ----------

type Environment struct {
	OS           string            `json:"os"`
	Shell        string            `json:"shell"`
	Editors      []string          `json:"editors"`
	Browsers     []string          `json:"browsers"`
	Languages    []string          `json:"languages"`
	Tools        []string          `json:"tools"`
	Notes        []string          `json:"notes"`
	AppVersions  map[string]string `json:"app_versions,omitempty"`
}

type RecentActivity struct {
	Goal        string         `json:"goal"`         // high-level focus: "debug WebRTC SFU", "organize projects"
	WorkingOn   []string       `json:"working_on"`   // current project names
	LastActions []ActivityItem `json:"last_actions"` // latest actions in order
	Context     []string       `json:"context"`      // extra short notes
}

type ActivityItem struct {
	When        time.Time `json:"when"`        // RFC3339 when marshalled
	Category    string    `json:"category"`    // "coding" | "debugging" | "learning" | "research" | "ops"
	What        string    `json:"what"`        // what you did
	Where       string    `json:"where"`       // folder/repo/area
	Outcome     string    `json:"outcome"`     // result: "blocked", "done", "partial"
	NextStep    string    `json:"next_step"`   // what you plan next
	References  []string  `json:"references"`  // links, filenames, commands (optional)
	Difficulty  int       `json:"difficulty"`  // 1-10
	TimeSpentMin int      `json:"time_spent_min"`
}

type ExecResult struct {
	Cmd      string `json:"cmd"`
	Cwd      string `json:"cwd"`
	ExitCode int    `json:"exit_code"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	Blocked  bool   `json:"blocked"`
	Error    string `json:"error,omitempty"`
}

type FollowupPayload struct {
	PreviousPhase    string       `json:"previous_phase"`
	ExecutedCommands []ExecResult `json:"executed_commands"`
}

type LLMResponseV2 struct {
	Phase        string       `json:"phase"`         // "L1_scan" | "L2_deep_scan" | "L3_confirm"
	Summary      string       `json:"summary"`
	Commands     []LLMCommand `json:"commands"`
	NeedFollowup bool         `json:"need_followup"`
	StopReason   string       `json:"stop_reason"`   // "found" | "not_found" | "needs_more_data"
	NextPrompt   string       `json:"next_prompt"`   // prompt to send back with command outputs
	FinalAnswer  string       `json:"final_answer"`
	Warnings     []string     `json:"warnings"`
}
