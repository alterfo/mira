package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type widgetVariant struct {
	Text   string `json:"text"`
	Views  int64  `json:"views"`
	Clicks int64  `json:"clicks"`
}

type widget struct {
	ID        string        `json:"id"`
	Name      string        `json:"name"`
	Page      string        `json:"page"`
	Locale    string        `json:"locale"`
	Enabled   bool          `json:"enabled"`
	WeightA   int           `json:"weight_a"`
	CTA       string        `json:"cta"`
	Href      string        `json:"href"`
	VariantA  widgetVariant `json:"a"`
	VariantB  widgetVariant `json:"b"`
	UpdatedAt time.Time     `json:"updated_at"`
}

type widgetAssignment struct {
	ID      string `json:"id"`
	Variant string `json:"variant"`
	Text    string `json:"text"`
	CTA     string `json:"cta"`
	Href    string `json:"href"`
}

var (
	widgetIDPattern   = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,46}[a-z0-9])?$`)
	widgetPages       = map[string]bool{"all": true, "catalog": true}
	widgetLocales     = map[string]bool{"all": true, "en": true, "zh": true, "tr": true}
	errWidgetNotFound = errors.New("widget not found")
)

type widgetStore struct {
	path         string
	mu           sync.Mutex
	writeMu      sync.Mutex
	widgets      []widget
	generation   uint64
	savedVersion uint64
	stop         chan struct{}
	done         chan struct{}
	closeOnce    sync.Once
}

func newWidgetStore(path string) *widgetStore {
	return &widgetStore{path: path}
}

func (s *widgetStore) Init() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	raw, err := os.ReadFile(s.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil {
		if err := json.Unmarshal(raw, &s.widgets); err != nil {
			return fmt.Errorf("widgets file: %w", err)
		}
		for i := range s.widgets {
			if err := validateWidget(&s.widgets[i]); err != nil {
				return fmt.Errorf("widget %d: %w", i, err)
			}
		}
	}
	s.stop = make(chan struct{})
	s.done = make(chan struct{})
	go s.flushLoop()
	return nil
}

func (s *widgetStore) flushLoop() {
	defer close(s.done)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if err := s.flush(); err != nil {
				fmt.Fprintln(os.Stderr, "widgets flush:", err)
			}
		case <-s.stop:
			return
		}
	}
}

func (s *widgetStore) Close() error {
	s.closeOnce.Do(func() {
		close(s.stop)
		<-s.done
	})
	return s.flush()
}

func (s *widgetStore) list() []widget {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]widget(nil), s.widgets...)
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *widgetStore) save(w widget) error {
	if err := validateWidget(&w); err != nil {
		return err
	}
	now := time.Now().UTC()
	s.mu.Lock()
	index := -1
	for i := range s.widgets {
		if s.widgets[i].ID == w.ID {
			index = i
			break
		}
	}
	if index >= 0 {
		old := s.widgets[index]
		w.VariantA.Views = old.VariantA.Views
		w.VariantA.Clicks = old.VariantA.Clicks
		w.VariantB.Views = old.VariantB.Views
		w.VariantB.Clicks = old.VariantB.Clicks
		w.UpdatedAt = now
		s.widgets[index] = w
	} else {
		w.UpdatedAt = now
		s.widgets = append(s.widgets, w)
	}
	s.generation++
	s.mu.Unlock()
	return s.flush()
}

func (s *widgetStore) assign(visitor, page, locale string) []widgetAssignment {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]widgetAssignment, 0, len(s.widgets))
	for i := range s.widgets {
		w := &s.widgets[i]
		if !w.Enabled || !widgetMatches(*w, page, locale) {
			continue
		}
		variant := pickVariant(visitor, w.ID, w.WeightA)
		if variant == "A" {
			w.VariantA.Views++
			out = append(out, widgetAssignment{ID: w.ID, Variant: "A", Text: w.VariantA.Text, CTA: w.CTA, Href: w.Href})
		} else {
			w.VariantB.Views++
			out = append(out, widgetAssignment{ID: w.ID, Variant: "B", Text: w.VariantB.Text, CTA: w.CTA, Href: w.Href})
		}
	}
	if len(out) > 0 {
		s.generation++
	}
	return out
}

func (s *widgetStore) click(id, variant, visitor string) bool {
	if variant != "A" && variant != "B" || visitor == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.widgets {
		w := &s.widgets[i]
		if w.ID != id {
			continue
		}
		if variant == "A" {
			w.VariantA.Clicks++
		} else {
			w.VariantB.Clicks++
		}
		s.generation++
		return true
	}
	return false
}

func (s *widgetStore) reset(id string) error {
	s.mu.Lock()
	for i := range s.widgets {
		if s.widgets[i].ID != id {
			continue
		}
		s.widgets[i].VariantA.Views = 0
		s.widgets[i].VariantA.Clicks = 0
		s.widgets[i].VariantB.Views = 0
		s.widgets[i].VariantB.Clicks = 0
		s.generation++
		s.mu.Unlock()
		return s.flush()
	}
	s.mu.Unlock()
	return errWidgetNotFound
}

func (s *widgetStore) flush() error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	if s.generation == s.savedVersion {
		s.mu.Unlock()
		return nil
	}
	generation := s.generation
	snapshot := append([]widget(nil), s.widgets...)
	s.mu.Unlock()
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := writeWidgetFile(s.path, data); err != nil {
		return err
	}
	s.mu.Lock()
	if generation > s.savedVersion {
		s.savedVersion = generation
	}
	s.mu.Unlock()
	return nil
}

func writeWidgetFile(path string, data []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".widgets-*.tmp")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if dir, err := os.Open(filepath.Dir(path)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}

func pickVariant(visitor, id string, weightA int) string {
	if weightA <= 0 {
		return "B"
	}
	if weightA >= 100 {
		return "A"
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(visitor))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(id))
	if int(h.Sum64()%100) < weightA {
		return "A"
	}
	return "B"
}

func widgetMatches(w widget, page, locale string) bool {
	if w.Locale != "all" && w.Locale != locale {
		return false
	}
	return w.Page == "all" || w.Page == page
}

func validWidgetHref(value string) bool {
	if value == "" {
		return true
	}
	if strings.HasPrefix(value, "#") {
		return len(value) > 1
	}
	if strings.HasPrefix(value, "/") {
		return !strings.HasPrefix(value, "//")
	}
	return strings.HasPrefix(value, "https://mira.alterfo.ru/")
}

func validateWidget(w *widget) error {
	w.ID = strings.TrimSpace(w.ID)
	w.Name = strings.TrimSpace(w.Name)
	w.Page = strings.TrimSpace(w.Page)
	w.Locale = strings.TrimSpace(w.Locale)
	w.VariantA.Text = strings.TrimSpace(w.VariantA.Text)
	w.VariantB.Text = strings.TrimSpace(w.VariantB.Text)
	w.CTA = strings.TrimSpace(w.CTA)
	w.Href = strings.TrimSpace(w.Href)
	if w.Name == "" {
		w.Name = w.ID
	}
	if !widgetIDPattern.MatchString(w.ID) {
		return errors.New("id must be 1-48 lowercase letters, digits or hyphens")
	}
	if len([]rune(w.Name)) > 80 {
		return errors.New("name must be at most 80 characters")
	}
	if !widgetPages[w.Page] && !widgetIDPattern.MatchString(w.Page) {
		return errors.New("page must be all, catalog or a product slug")
	}
	if !widgetLocales[w.Locale] {
		return errors.New("locale must be all, en, zh or tr")
	}
	if w.WeightA < 1 || w.WeightA > 99 {
		return errors.New("weight for variant A must be 1-99")
	}
	if w.VariantA.Text == "" || w.VariantB.Text == "" {
		return errors.New("both variants need text")
	}
	if len([]rune(w.VariantA.Text)) > 320 || len([]rune(w.VariantB.Text)) > 320 {
		return errors.New("variant text must be at most 320 characters")
	}
	if len([]rune(w.CTA)) > 60 {
		return errors.New("CTA must be at most 60 characters")
	}
	if (w.CTA == "") != (w.Href == "") {
		return errors.New("CTA and href must be set together")
	}
	if !validWidgetHref(w.Href) {
		return errors.New("href must be an internal path, an anchor or https://mira.alterfo.ru/")
	}
	return nil
}
