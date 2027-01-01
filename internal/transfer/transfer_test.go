package transfer

import (
	"reflect"
	"testing"

	"github.com/bitcanon/natt/internal/model"
)

func TestRoundTrip(t *testing.T) {
	tasks := []model.Task{
		{ID: 1, Title: `Fix "quotes" | pipes, commas \ slash`, Owner: "admin", Project: "home", Tags: []string{"a", "b"},
			Status: model.TaskInProgress, Priority: model.PriorityHigh, Due: "2030-01-02", URL: "https://example.com",
			TicketID: "T-1", Notes: []string{"first | note", "second"}},
		{ID: 2, Title: "Plain", Status: model.TaskPending, Priority: model.PriorityNormal},
	}
	for _, format := range Formats {
		data, err := Encode(format, tasks)
		if err != nil {
			t.Fatal(format, err)
		}
		got, err := Decode(format, data)
		if err != nil {
			t.Fatal(format, err)
		}
		if !reflect.DeepEqual(got, tasks) {
			t.Errorf("%s round trip:\n got %+v\nwant %+v", format, got, tasks)
		}
	}
}

func TestDecodeRejectsMalformed(t *testing.T) {
	for format, input := range map[Format]string{
		JSON:     `[{"title":"x","bogus":1}]`,
		CSV:      "id,title\n1,x\n",
		Markdown: "not a table\n",
	} {
		if _, err := Decode(format, []byte(input)); err == nil {
			t.Errorf("%s accepted %q", format, input)
		}
	}
}
