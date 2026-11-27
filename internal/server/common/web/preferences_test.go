package web

import (
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type preferenceMemory struct {
	id       util.UUID
	p        model.UserPreferences
	writes   int
	readErr  error
	writeErr error
}

func (s *preferenceMemory) GetUserPreferences(id util.UUID) (model.UserPreferences, error) {
	s.id = id
	return s.p, s.readErr
}
func (s *preferenceMemory) SaveUserPreferences(id util.UUID, p model.UserPreferences) error {
	s.id = id
	if s.writeErr != nil {
		return s.writeErr
	}
	s.p = p
	s.writes++
	return nil
}

func TestUserPreferencesValidatesLanguageAndUsesSessionIdentity(t *testing.T) {
	s := &preferenceMemory{p: model.UserPreferences{Language: model.LanguageRussian, Theme: model.ThemeDark}}
	id := util.New()
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"language":"en"}`, http.StatusOK},
		{`{"language":"xx"}`, http.StatusUnprocessableEntity},
		{`{"language":""}`, http.StatusUnprocessableEntity},
		{`{"language":"ru","identity_id":"other-user"}`, http.StatusBadRequest},
	} {
		w := httptest.NewRecorder()
		UserPreferences(w, httptest.NewRequest(http.MethodPut, "/preferences", strings.NewReader(tc.body)), s, id)
		if w.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.body, w.Code, w.Body.String())
		}
	}
	if s.id != id || s.writes != 1 || s.p.Language != model.LanguageEnglish || s.p.Theme != model.ThemeDark {
		t.Fatal(s)
	}
	w := httptest.NewRecorder()
	UserPreferences(w, httptest.NewRequest(http.MethodGet, "/preferences", nil), s, id)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"language":"en"`) || !strings.Contains(w.Body.String(), `"theme":"dark"`) {
		t.Fatal(w)
	}
}

func TestUserPreferencesPayload(t *testing.T) {
	for _, tc := range []struct {
		body   string
		status int
		want   model.UserPreferences
	}{
		{`{"language":"system","theme":"system"}`, http.StatusOK, model.DefaultUserPreferences()},
		{`{"language":"ru","theme":"light"}`, http.StatusOK, model.UserPreferences{Language: model.LanguageRussian, Theme: model.ThemeLight}},
		{`{"language":"en","theme":"dark"}`, http.StatusOK, model.UserPreferences{Language: model.LanguageEnglish, Theme: model.ThemeDark}},
		{`{"language":"system"}`, http.StatusOK, model.UserPreferences{Language: model.LanguageSystem, Theme: model.ThemeDark}},
		{`{}`, http.StatusUnprocessableEntity, model.UserPreferences{}},
		{`{"theme":"dark"}`, http.StatusUnprocessableEntity, model.UserPreferences{}},
		{`{"language":null,"theme":"dark"}`, http.StatusUnprocessableEntity, model.UserPreferences{}},
		{`{"language":"en","theme":""}`, http.StatusUnprocessableEntity, model.UserPreferences{}},
		{`{"language":"en","theme":"auto"}`, http.StatusUnprocessableEntity, model.UserPreferences{}},
		{`{"language":"en","theme":"DARK"}`, http.StatusUnprocessableEntity, model.UserPreferences{}},
		{`{"language":"en","theme":null}`, http.StatusUnprocessableEntity, model.UserPreferences{}},
		{`{"language":"en","theme":42}`, http.StatusUnprocessableEntity, model.UserPreferences{}},
		{`{"language":"en","theme":{}}`, http.StatusUnprocessableEntity, model.UserPreferences{}},
		{`{"language":"en","theme":"dark","identity_id":"other"}`, http.StatusBadRequest, model.UserPreferences{}},
		{`{"language":"en","theme":`, http.StatusBadRequest, model.UserPreferences{}},
	} {
		t.Run(tc.body, func(t *testing.T) {
			before := model.UserPreferences{Language: model.LanguageRussian, Theme: model.ThemeDark}
			s := &preferenceMemory{p: before}
			id := util.New()
			w := httptest.NewRecorder()
			UserPreferences(w, httptest.NewRequest(http.MethodPut, "/preferences", strings.NewReader(tc.body)), s, id)
			if w.Code != tc.status {
				t.Fatalf("status %d, want %d: %s", w.Code, tc.status, w.Body.String())
			}
			if tc.status != http.StatusOK {
				if s.writes != 0 || s.p != before {
					t.Fatalf("invalid request changed preferences: %+v", s)
				}
				return
			}
			var response model.UserPreferences
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response != tc.want || s.p != tc.want || s.id != id || s.writes != 1 {
				t.Fatalf("response=%+v store=%+v error=%v", response, s, err)
			}
		})
	}
}

func TestUserPreferencesStorageErrors(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		s := &preferenceMemory{p: model.DefaultUserPreferences(), readErr: errors.New("read failed")}
		w := httptest.NewRecorder()
		UserPreferences(w, httptest.NewRequest(method, "/preferences", strings.NewReader(`{"language":"en"}`)), s, util.New())
		if w.Code != http.StatusInternalServerError || s.writes != 0 {
			t.Fatalf("%s: %d writes=%d", method, w.Code, s.writes)
		}
	}
	s := &preferenceMemory{p: model.DefaultUserPreferences(), writeErr: errors.New("write failed")}
	w := httptest.NewRecorder()
	UserPreferences(w, httptest.NewRequest(http.MethodPut, "/preferences", strings.NewReader(`{"language":"en","theme":"light"}`)), s, util.New())
	if w.Code != http.StatusInternalServerError || s.writes != 0 {
		t.Fatalf("status=%d writes=%d", w.Code, s.writes)
	}
}
