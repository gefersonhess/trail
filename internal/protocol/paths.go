package protocol

import "encoding/json"

const (
	NotifyProgress = "review/progress"
	NotifyPaths    = "review/paths"
	NotifyDegraded = "review/degraded"
	NotifyFailed   = "review/failed"
)

// Notification is a message the server sends without being asked; it gets
// no answer.
type Notification struct {
	method string
	params any
}

var _ json.Marshaler = Notification{}

func Notify(method string, params any) Notification {
	return Notification{method: method, params: params}
}

func (n Notification) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		JSONRPC string `json:"jsonrpc"`
		Method  string `json:"method"`
		Params  any    `json:"params"`
	}{JSONRPC: JSONRPC, Method: n.method, Params: n.params})
}

type Phase string

const (
	PhaseLoading Phase = "loading"
	PhaseWalking Phase = "walking"
)

// Progress counts functions whose callers have been found, out of how many
// the walk has found so far; both are 0 while loading.
type Progress struct {
	Review   ReviewID `json:"review"`
	Phase    Phase    `json:"phase"`
	Language string   `json:"language"`
	Done     int      `json:"done"`
	Total    int      `json:"total"`
}

type Paths struct {
	Review ReviewID `json:"review"`
	Final  bool     `json:"final"`
	Nodes  []Node   `json:"nodes"`
	Paths  []Path   `json:"paths"`
}

type Path struct {
	ID        string   `json:"id"`
	Entries   []string `json:"entries"`
	Changes   []string `json:"changes"`
	Rows      []Row    `json:"rows"`
	Edges     []Edge   `json:"edges"`
	Truncated bool     `json:"truncated"`
	// Tests are the tests that call a node in Rows, in row order.
	Tests []TestCall `json:"tests"`
	// Untested are the changes no test reaches, directly or through the
	// functions above them.
	Untested []string `json:"untested"`
}

// TestCall is a test calling a node of the path, on the lines where it calls
// it, in the test's file.
type TestCall struct {
	Test  string `json:"test"`
	Calls string `json:"calls"`
	Lines []int  `json:"lines"`
}

type Row struct {
	Node  string `json:"node"`
	Depth int    `json:"depth"`
	// Join is true on a node an earlier tree of the path already showed; its
	// calls aren't repeated under it.
	Join bool `json:"join"`
}

type EdgeSource string

const (
	EdgeLSP       EdgeSource = "lsp"
	EdgeNameMatch EdgeSource = "name_match"
)

type Edge struct {
	From   string     `json:"from"`
	To     string     `json:"to"`
	Source EdgeSource `json:"source"`
	Via    string     `json:"via,omitempty"`
	// Lines are where From calls To, in From's file at the head, in order.
	Lines []int `json:"lines"`
}

type Degraded struct {
	Review   ReviewID `json:"review"`
	Language string   `json:"language"`
	Reason   string   `json:"reason"`
}

type Failed struct {
	Review ReviewID    `json:"review"`
	Error  ErrorObject `json:"error"`
}
