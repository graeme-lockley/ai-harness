package api

// ProjectAddRequest is the POST /projects body.
type ProjectAddRequest struct {
	URL string `json:"url"`
}

// Project is a registered project.
type Project struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	URL      string   `json:"url"`
	Position int      `json:"position"`
	State    string   `json:"state"`
	Boards   []string `json:"boards"`
}

// Error is the error response body.
type Error struct {
	Error ErrorBody `json:"error"`
}

// ErrorBody carries a stable code and a human message.
type ErrorBody struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}
