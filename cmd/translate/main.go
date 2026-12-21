package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Product struct {
	Slug    string   `json:"slug"`
	Title   string   `json:"title"`
	Summary string   `json:"summary"`
	Get     []string `json:"get"`
	Send    []string `json:"send"`
}

type generateRequest struct {
	Model     string         `json:"model"`
	Prompt    string         `json:"prompt"`
	Stream    bool           `json:"stream"`
	Think     bool           `json:"think"`
	KeepAlive string         `json:"keep_alive"`
	Format    string         `json:"format"`
	Options   map[string]any `json:"options"`
}

type generateChunk struct {
	Response string `json:"response"`
	Done     bool   `json:"done"`
	Error    string `json:"error"`
}

func readJSON(path string, dst any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, dst)
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(path, b, 0o644)
}

func promptFor(lang string, products []Product) (string, error) {
	name, code, note := "", "", ""
	switch lang {
	case "zh":
		name, code = "Simplified Chinese", "zh-Hans"
		note = "Use concise natural Simplified Chinese with full-width punctuation. Keep widely used technical names in Latin script."
	case "tr":
		name, code = "Turkish", "tr"
		note = "Use clear, natural, professional Turkish. Address the buyer as siz. Keep widely used technical names in Latin script."
	default:
		return "", fmt.Errorf("unsupported language %q", lang)
	}
	input, err := json.Marshal(products)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "You translate service copy for Mira, a catalogue of small, fixed-scope professional services.\n")
	fmt.Fprintf(&b, "Translate the English records below into %s (%s).\n", name, code)
	fmt.Fprintf(&b, "Return one JSON object with one key, products. Its value is an array of exactly %d translated records, in the same order.\n", len(products))
	b.WriteString("Each record must contain exactly these keys: slug, title, summary, get, send.\n")
	b.WriteString("- slug stays exactly as given.\n")
	b.WriteString("- title is the translated product name.\n")
	b.WriteString("- summary is one concise sentence that keeps the scope and avoids hype.\n")
	b.WriteString("- get has exactly three strings. send has exactly two strings.\n")
	b.WriteString("- Translate every item. Do not skip, merge, add, or reorder records or items.\n")
	b.WriteString("- Keep numbers, product names, and currency text as in the source. Mira stays Mira.\n")
	b.WriteString("- Do not add claims, prices, deadlines, or promises that the source does not make.\n")
	fmt.Fprintf(&b, "- %s\n", note)
	b.WriteString("- No Markdown, no notes, no extra keys.\n\n")
	b.WriteString("ENGLISH INPUT:\n")
	b.Write(input)
	b.WriteByte('\n')
	return b.String(), nil
}

func decodeProducts(raw []byte) ([]Product, error) {
	trimmed := bytes.TrimSpace(raw)
	var wrapped struct {
		Products []Product `json:"products"`
	}
	if err := json.Unmarshal(trimmed, &wrapped); err == nil && len(wrapped.Products) > 0 {
		return wrapped.Products, nil
	}
	start := bytes.IndexByte(trimmed, '{')
	end := bytes.LastIndexByte(trimmed, '}')
	if start >= 0 && end > start {
		if err := json.Unmarshal(trimmed[start:end+1], &wrapped); err == nil && len(wrapped.Products) > 0 {
			return wrapped.Products, nil
		}
	}
	start = bytes.IndexByte(trimmed, '[')
	end = bytes.LastIndexByte(trimmed, ']')
	if start >= 0 && end > start {
		if err := json.Unmarshal(trimmed[start:end+1], &wrapped.Products); err == nil && len(wrapped.Products) > 0 {
			return wrapped.Products, nil
		}
	}
	return nil, fmt.Errorf("response is not a translation JSON object: %s", clip(string(trimmed), 600))
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func validateBatch(got, want []Product) error {
	if len(got) != len(want) {
		return fmt.Errorf("got %d records, want %d", len(got), len(want))
	}
	for i := range want {
		g := got[i]
		w := want[i]
		if g.Slug != w.Slug {
			return fmt.Errorf("record %d has slug %q, want %q", i, g.Slug, w.Slug)
		}
		if strings.TrimSpace(g.Title) == "" || strings.TrimSpace(g.Summary) == "" {
			return fmt.Errorf("record %s has an empty title or summary", g.Slug)
		}
		if len(g.Get) != len(w.Get) || len(g.Send) != len(w.Send) {
			return fmt.Errorf("record %s has get=%d send=%d, want get=%d send=%d", g.Slug, len(g.Get), len(g.Send), len(w.Get), len(w.Send))
		}
		for _, s := range append([]string{g.Title, g.Summary}, append(g.Get, g.Send...)...) {
			if strings.TrimSpace(s) == "" {
				return fmt.Errorf("record %s has an empty string", g.Slug)
			}
		}
	}
	return nil
}

func callOllama(ctx context.Context, endpoint, model string, req generateRequest) ([]byte, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/api/generate", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("ollama HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	dec := json.NewDecoder(resp.Body)
	var out strings.Builder
	for {
		var chunk generateChunk
		if err := dec.Decode(&chunk); err != nil {
			if err == io.EOF {
				break
			}
			return nil, err
		}
		if chunk.Error != "" {
			return nil, fmt.Errorf("ollama: %s", chunk.Error)
		}
		out.WriteString(chunk.Response)
		if chunk.Done {
			break
		}
	}
	return []byte(out.String()), nil
}

func main() {
	lang := flag.String("lang", "", "target language: zh or tr")
	batch := flag.Int("batch", 10, "records per request")
	model := flag.String("model", "qwen3.8:latest", "Ollama model")
	endpoint := flag.String("endpoint", "http://192.168.88.193:11434", "Ollama endpoint")
	timeout := flag.Duration("timeout", 20*time.Minute, "timeout per request")
	flag.Parse()
	if *lang == "" {
		fmt.Fprintln(os.Stderr, "missing -lang")
		os.Exit(2)
	}
	if *batch < 1 {
		fmt.Fprintln(os.Stderr, "batch must be positive")
		os.Exit(2)
	}
	var source []Product
	if err := readJSON(filepath.Join("data", "products.en.json"), &source); err != nil {
		fmt.Fprintln(os.Stderr, "read source:", err)
		os.Exit(1)
	}
	statePath := filepath.Join("data", ".translate."+*lang+".json")
	var done []Product
	if err := readJSON(statePath, &done); err != nil && !os.IsNotExist(err) {
		fmt.Fprintln(os.Stderr, "read state:", err)
		os.Exit(1)
	}
	if len(done) > len(source) {
		fmt.Fprintln(os.Stderr, "state has too many records")
		os.Exit(1)
	}
	if err := validateBatch(done, source[:len(done)]); err != nil {
		fmt.Fprintln(os.Stderr, "state does not match source:", err)
		os.Exit(1)
	}
	for start := len(done); start < len(source); start += *batch {
		end := start + *batch
		if end > len(source) {
			end = len(source)
		}
		prompt, err := promptFor(*lang, source[start:end])
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		req := generateRequest{
			Model:     *model,
			Prompt:    prompt,
			Stream:    true,
			Think:     false,
			KeepAlive: "30m",
			Format:    "json",
			Options: map[string]any{
				"temperature": 0.2,
				"top_p":       0.85,
				"num_predict": 6000,
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), *timeout)
		started := time.Now()
		raw, err := callOllama(ctx, *endpoint, *model, req)
		cancel()
		if err != nil {
			fmt.Fprintf(os.Stderr, "batch %d-%d: %v\n", start, end, err)
			os.Exit(1)
		}
		got, err := decodeProducts(raw)
		if err != nil {
			_ = os.WriteFile(filepath.Join("data", ".translate."+*lang+".fail.txt"), raw, 0o644)
			fmt.Fprintf(os.Stderr, "batch %d-%d: %v\n", start, end, err)
			os.Exit(1)
		}
		if err := validateBatch(got, source[start:end]); err != nil {
			_ = os.WriteFile(filepath.Join("data", ".translate."+*lang+".fail.txt"), raw, 0o644)
			fmt.Fprintf(os.Stderr, "batch %d-%d: %v\n", start, end, err)
			os.Exit(1)
		}
		done = append(done, got...)
		if err := writeJSON(statePath, done); err != nil {
			fmt.Fprintln(os.Stderr, "write state:", err)
			os.Exit(1)
		}
		fmt.Printf("%s: %d/%d records, %s\n", *lang, len(done), len(source), time.Since(started).Round(time.Second))
	}
	if len(done) != len(source) {
		fmt.Fprintln(os.Stderr, "incomplete translation")
		os.Exit(1)
	}
	if err := writeJSON(filepath.Join("data", "products."+*lang+".json"), done); err != nil {
		fmt.Fprintln(os.Stderr, "write output:", err)
		os.Exit(1)
	}
	if err := os.Remove(statePath); err != nil && !os.IsNotExist(err) {
		fmt.Fprintln(os.Stderr, "remove state:", err)
		os.Exit(1)
	}
	fmt.Printf("%s: wrote %d records\n", *lang, len(done))
}
