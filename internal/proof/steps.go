package proof

import (
	"encoding/json"
	"fmt"

	"code.kilantis.com/ordos-board/internal/validate"
)

// Known step types have structured data. Other types retain their own payload.
func checkStepData(faults *validate.Errors, field string, step Step) {
	require := func(key string, target any) bool {
		raw, ok := step.Data[key]
		if !ok || string(raw) == "null" || json.Unmarshal(raw, target) != nil {
			faults.Add(field+".data."+key, "a value of the expected type", "missing or invalid")
			return false
		}
		return true
	}
	requireText := func(key string) {
		var text string
		if require(key, &text) && text == "" {
			faults.Add(field+".data."+key, "a nonempty string", "empty")
		}
	}
	incomplete := step.Status == "interrupted" || step.Status == "skipped" || step.Status == "failed"
	switch step.Type {
	case "api":
		var request struct {
			Method string `json:"method"`
			URL    string `json:"url"`
		}
		if require("request", &request) && (request.Method == "" || request.URL == "") {
			faults.Add(field+".data.request", "method and url", "missing")
		}
		var response struct {
			Status int `json:"status"`
		}
		if (!incomplete || step.Data["response"] != nil) && require("response", &response) && (response.Status < 100 || response.Status > 599) {
			faults.Add(field+".data.response.status", "an HTTP status", fmt.Sprint(response.Status))
		}
	case "cli":
		requireText("command")
		var exit int
		if !incomplete || step.Data["exit"] != nil {
			require("exit", &exit)
		}
	case "sql":
		requireText("query")
		var columns []string
		var rows [][]any
		if require("columns", &columns) {
			for i, column := range columns {
				if column == "" {
					faults.Add(fmt.Sprintf("%s.data.columns[%d]", field, i), "a nonempty column name", "empty")
				}
			}
		}
		if require("rows", &rows) {
			for i, row := range rows {
				if len(row) != len(columns) {
					faults.Add(fmt.Sprintf("%s.data.rows[%d]", field, i), "one value per column", "different width")
				}
			}
		}
	case "ui":
		requireText("url")
		requireText("action")
	case "file":
		requireText("path")
		if _, ok := step.Data["content"]; !ok {
			faults.Add(field+".data.content", "recorded content", "missing")
		}
	}
}

func checkChanges(faults *validate.Errors, field string, section Section) {
	if section.Type != "changes" {
		return
	}
	var changes []struct {
		Reason string `json:"reason,omitempty"`
		Kind   string `json:"kind"`
		Name   string `json:"name"`
		Change string `json:"change"`
	}
	if len(section.Data) == 0 || string(section.Data) == "null" || json.Unmarshal(section.Data, &changes) != nil {
		faults.Add(field+".data", "a list of changes", "missing or invalid")
		return
	}
	for i, change := range changes {
		if change.Kind == "" || change.Name == "" || (change.Change != "added" && change.Change != "updated" && change.Change != "removed") {
			faults.Add(fmt.Sprintf("%s.data[%d]", field, i), "kind, name and added/updated/removed change", "missing or invalid")
		}
	}
}
