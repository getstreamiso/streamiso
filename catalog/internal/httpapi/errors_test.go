package httpapi

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"reflect"
	"testing"

	"streamiso/internal/app"
	"streamiso/internal/domain"
)

func body(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("not JSON: %q", w.Body.String())
	}
	return m
}

// An error answer keeps its English message in "error" (what the TV apps show) and adds the code the pages
// translate, and "params" only when there are values.
func TestErrorsCarryACode(t *testing.T) {
	w := httptest.NewRecorder()
	jsonError(w, 409, "nothing_playing", "Nothing is playing")
	if got, want := body(t, w), map[string]any{"error": "Nothing is playing", "code": "nothing_playing"}; !reflect.DeepEqual(got, want) {
		t.Errorf("jsonError gave %v, want %v", got, want)
	}

	_, err := domain.CleanMeta(map[string]any{"year": 3000.0})
	var ve *domain.ValueError
	if !errors.As(err, &ve) {
		t.Fatalf("CleanMeta(year 3000) gave %v, want a ValueError", err)
	}
	if ve.Code != "out_of_range" || !reflect.DeepEqual(ve.Params, map[string]any{"field": "year", "min": int64(1888), "max": int64(2100)}) {
		t.Errorf("CleanMeta(year 3000) gave code %q, params %v", ve.Code, ve.Params)
	}

	w = httptest.NewRecorder()
	answerError(w, &app.Failure{Status: 400, Code: "out_of_range", Msg: ve.Msg, Params: ve.Params})
	got := body(t, w)
	want := map[string]any{"error": "Year: use a value between 1888 and 2100", "code": "out_of_range",
		"params": map[string]any{"field": "year", "min": 1888.0, "max": 2100.0}}
	if w.Code != 400 || !reflect.DeepEqual(got, want) {
		t.Errorf("answerError gave %d %v, want 400 %v", w.Code, got, want)
	}
}
