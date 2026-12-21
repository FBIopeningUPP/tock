package htapi

// User is the authenticated account.
type User struct {
	ID          string `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	FullName    string `json:"full_name"`
	Photo       string `json:"photo"`
	Timezone    string `json:"timezone"`
	CreatedAt   string `json:"created_at"`
}

type userEnvelope struct {
	Data User `json:"data"`
}

// Stat is one named slice of time (project, language, editor, ...).
type Stat struct {
	Name         string  `json:"name"`
	TotalSeconds float64 `json:"total_seconds"`
	Percent      float64 `json:"percent"`
	Text         string  `json:"text"`
	Color        string  `json:"color"`
}

// Stats is the payload of /api/v1/users/{id}/stats.
type Stats struct {
	Username     string  `json:"username"`
	UserID       string  `json:"user_id"`
	Status       string  `json:"status"`
	Start        string  `json:"start"`
	End          string  `json:"end"`
	TotalSeconds float64 `json:"total_seconds"`
	DailyAverage float64 `json:"daily_average"`
	HumanTotal   string  `json:"human_readable_total"`
	Projects     []Stat  `json:"projects"`
	Languages    []Stat  `json:"languages"`
	Editors      []Stat  `json:"editors"`
	Machines     []Stat  `json:"machines"`
	OperatingSys []Stat  `json:"operating_systems"`
	Categories   []Stat  `json:"categories"`
	Branches     []Stat  `json:"branches"`
	Streak       int     `json:"streak"`
}

type statsEnvelope struct {
	Data Stats `json:"data"`
}

// Summary projects one local day.
type Summary struct {
	GrandTotal struct {
		TotalSeconds float64 `json:"total_seconds"`
		Text         string  `json:"text"`
	} `json:"grand_total"`
	Projects []Stat `json:"projects"`
	Range    struct {
		Date     string `json:"date"`
		Start    string `json:"start"`
		End      string `json:"end"`
		Text     string `json:"text"`
		Timezone string `json:"timezone"`
	} `json:"range"`
}

type summariesEnvelope struct {
	Data []Summary `json:"data"`
}

// Heartbeat is one editor event. Only the fields tock uses are mapped.
type Heartbeat struct {
	ID                 int64   `json:"id"`
	Project            string  `json:"project"`
	Branch             string  `json:"branch"`
	Category           string  `json:"category"`
	Editor             string  `json:"editor"`
	Entity             string  `json:"entity"`
	Language           string  `json:"language"`
	Machine            string  `json:"machine"`
	OperatingSystem    string  `json:"operating_system"`
	Type               string  `json:"type"`
	Time               float64 `json:"time"`
	IsWrite            *bool   `json:"is_write"`
	DeletedAt          *string `json:"deleted_at"`
	AIModel            string  `json:"ai_model"`
	AISession          string  `json:"ai_session"`
	AISubscriptionPlan string  `json:"ai_subscription_plan"`
	AIInputTokens      int64   `json:"ai_input_tokens"`
	AIOutputTokens     int64   `json:"ai_output_tokens"`
	AILineChanges      *int64  `json:"ai_line_changes"`
	HumanLineChanges   *int64  `json:"human_line_changes"`
}

// IsAI reports whether a heartbeat was produced by an AI agent.
func (h Heartbeat) IsAI() bool {
	return h.Category == "ai coding" || h.AIModel != "" || h.AISession != ""
}

type heartbeatsEnvelope struct {
	StartTime    string      `json:"start_time"`
	EndTime      string      `json:"end_time"`
	TotalSeconds float64     `json:"total_seconds"`
	Heartbeats   []Heartbeat `json:"heartbeats"`
}

type statusBarEnvelope struct {
	Data struct {
		GrandTotal struct {
			TotalSeconds float64 `json:"total_seconds"`
			Text         string  `json:"text"`
		} `json:"grand_total"`
	} `json:"data"`
}
