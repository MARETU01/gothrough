package handler_test

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFileChangeHTTP(t *testing.T) {
	_, h := setup(t)
	for _, tc := range []struct {
		body   string
		status int
		code   string
	}{
		{`{"action":"folder","name":"docs"}`, 200, ""},
		{`{"action":"text","directory":"docs","name":"note.md"}`, 200, ""},
		{`{"action":"text","directory":"docs","name":"note.md"}`, 409, "DESTINATION_EXISTS"},
		{`{"action":"rename","source":"docs/note.md","name":"new.md"}`, 400, "INVALID_FILE_CHANGE"},
		{`{"action":"move","source":"docs/note.md","directory":"","delete_version":"` + strings.Repeat("0", 64) + `"}`, 409, "SOURCE_CHANGED"},
		{`{"action":"text","name":"photo.png"}`, 400, "TEXT_TYPE_UNSUPPORTED"},
		{`{"action":"folder","name":"../outside"}`, 400, "INVALID_FILE_CHANGE"},
	} {
		res := post(t, h, "/api/file-change", "application/json", strings.NewReader(tc.body))
		var result struct{ Code, Name string }
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil ||
			res.Code != tc.status ||
			result.Code != tc.code ||
			(tc.status == 200 &&
				result.Name == "") {
			t.Fatalf("%s: %d %s", tc.body, res.Code, res.Body.String())
		}
	}
}
