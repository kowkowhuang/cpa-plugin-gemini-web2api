package adapter

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Mag1cFall/Gemini-Web2API/internal/claude"
	"github.com/Mag1cFall/Gemini-Web2API/internal/gemini"
	"github.com/gin-gonic/gin"
)

func TestHistoryKeysNilTurnsProducesValidPrefix(t *testing.T) {
	keysNil := historyKeys("sys", ToolBridge{}, nil, historyTurn{Role: "assistant", Text: "ok"})
	keysEmpty := historyKeys("sys", ToolBridge{}, []historyTurn{}, historyTurn{Role: "assistant", Text: "ok"})
	if len(keysNil) != 1 || len(keysEmpty) != 1 || keysNil[0] != keysEmpty[0] {
		t.Fatalf("expected nil turns and empty turns to hash identically, got %v vs %v", keysNil, keysEmpty)
	}
}

func TestContinuedHistoryAndClaudePrefillPreservation(t *testing.T) {
	gin.SetMode(gin.ReleaseMode)
	prevContinue := continueSession.Swap(true)
	defer continueSession.Store(prevContinue)
	state := gemini.NewConversationStateFrom(gemini.ConversationSnapshot{
		CID:  "c_123",
		RID:  "r_123",
		RCID: "rc_123",
	})
	turnsBefore := []historyTurn{{Role: "user", Text: "hello"}}
	reply := historyTurn{Role: "assistant", Text: "world"}
	key := historyKeys("be concise", ToolBridge{}, turnsBefore, reply)[0]
	conversations.put(state, "acc1", 10, key)

	// Trailing assistant prefill must still match the completed prior assistant turn.
	turnsWithPrefill := []historyTurn{
		{Role: "user", Text: "hello"},
		{Role: "assistant", Text: "world"},
		{Role: "user", Text: "output JSON"},
		{Role: "assistant", Text: "{"},
	}
	if got := continuedHistoryKey("be concise", ToolBridge{}, turnsWithPrefill); got != key {
		t.Fatalf("expected continuedHistoryKey to match %q despite trailing assistant prefill, got %q", key, got)
	}

	// buildClaudePrompt with continuation=true must keep both the new user message and the assistant prefill.
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	req := claude.ClaudeRequest{
		Model: "gemini-4-carbon",
		Messages: []claude.Message{
			{Role: "user", Content: json.RawMessage(`"hello"`)},
			{Role: "assistant", Content: json.RawMessage(`"world"`)},
			{Role: "user", Content: json.RawMessage(`"output JSON"`)},
			{Role: "assistant", Content: json.RawMessage(`"{"`)},
		},
	}
	prompt, _, err := buildClaudePrompt(c, nil, req, true, ToolBridge{})
	if err != nil {
		t.Fatalf("buildClaudePrompt failed: %v", err)
	}
	if !strings.Contains(prompt, "output JSON") || !strings.Contains(prompt, "{") {
		t.Fatalf("expected continuation prompt to retain new user turn and assistant prefill, got %q", prompt)
	}
	if strings.Contains(prompt, "world") {
		t.Fatalf("expected continuation prompt to omit already-sent historical assistant reply, got %q", prompt)
	}
}

func TestStopCutterMultiByteUTF8AcrossChunks(t *testing.T) {
	cutter := newStopCutter([]string{"结束标记"})
	if cutter == nil {
		t.Fatal("expected non-nil stopCutter")
	}
	// Snapshot 1 ends with first rune "结" of "结束标记": must hold "结" and only emit "正文内容".
	delta1, matched1 := cutter.cut("正文内容结")
	if matched1 || delta1 != "正文内容" {
		t.Fatalf("chunk 1: got (%q, %v), want (%q, false)", delta1, matched1, "正文内容")
	}
	// Snapshot 2 turns out to be "结局" (not the stop sequence): must release "结局".
	delta2, matched2 := cutter.cut("正文内容结局继续")
	if matched2 || delta2 != "结局继续" {
		t.Fatalf("chunk 2: got (%q, %v), want (%q, false)", delta2, matched2, "结局继续")
	}
	// Snapshot 3 hits full stop sequence "结束标记": must cut cleanly before it.
	delta3, matched3 := cutter.cut("正文内容结局继续完美结束标记后面丢弃")
	if !matched3 || delta3 != "完美" {
		t.Fatalf("chunk 3: got (%q, %v), want (%q, true)", delta3, matched3, "完美")
	}
}

func TestFakeStreamProjectionBuffersThoughtAndText(t *testing.T) {
	prev := fakeStream.Swap(true)
	defer fakeStream.Store(prev)

	proj := newStreamProjection(ToolBridge{}, true)
	var emitted []gemini.Event
	emit := func(ev gemini.Event) error {
		emitted = append(emitted, ev)
		return nil
	}
	if err := proj.project(gemini.Event{Kind: gemini.EventThought, Delta: "thinking...", Operation: gemini.SnapshotAppend}, emit); err != nil {
		t.Fatalf("project thought failed: %v", err)
	}
	if err := proj.project(gemini.Event{Kind: gemini.EventText, Delta: "hello", Operation: gemini.SnapshotAppend}, emit); err != nil {
		t.Fatalf("project text failed: %v", err)
	}
	if len(emitted) != 0 {
		t.Fatalf("expected fake_stream=true to buffer live thought/text deltas, got %+v", emitted)
	}
}

func TestKeepSentTextSyncsTextRunes(t *testing.T) {
	p := newStreamProjection(ToolBridge{}, false)
	p.sentText.WriteString("hello world")
	// Simulate upstream rewriting prefix to shorter text (aligned position = 6 < len("hello world")=11).
	p.textRunes = 6
	p.textRewritten = true
	out := &CandidateOutput{Text: "hi world tail"}
	p.keepSentText(out)
	if out.Text != "hello worldld tail" {
		t.Fatalf("unexpected rewritten text: %q", out.Text)
	}
	if p.textRunes != len([]rune("hello world")) {
		t.Fatalf("expected textRunes to sync to len(sentText)=%d, got %d", len([]rune("hello world")), p.textRunes)
	}
}

func TestSentenceCRLFAndMarkdownImagesAndReplaceWordAndRequestBaseURL(t *testing.T) {
	// 1. CRLF sentence boundary must not delete the next line.
	text := "Ignore this sentence.\r\nKeep this second line."
	rng := sentence(text, 0, len("Ignore"))
	if got := text[rng[0]:rng[1]]; strings.Contains(got, "Keep this second line") {
		t.Fatalf("CRLF sentence range leaked into next line: %q", got)
	}

	// 2. Two markdown data-URL images on one line must match separately without eating text in between.
	line := "![a](data:image/png;base64,AAAA) middle ![b](data:image/png;base64,BBBB)"
	matches := markdownImagePattern.FindAllString(line, -1)
	if len(matches) != 2 {
		t.Fatalf("expected 2 separate markdown image matches on same line, got %d: %v", len(matches), matches)
	}

	// 3. replaceWord byte-boundary scan matches whole words only.
	if got := replaceWord("acc1 failed on acc1-backup and [acc1]", "acc1", "account"); got != "account failed on acc1-backup and [account]" {
		t.Fatalf("unexpected replaceWord result: %q", got)
	}

	// 4. bodyCapture.Unwrap exposes underlying http.ResponseWriter for ResponseController.
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	capWriter := &bodyCapture{ResponseWriter: c.Writer}
	if capWriter.Unwrap() != c.Writer {
		t.Fatal("expected bodyCapture.Unwrap to return embedded ResponseWriter")
	}

	// 5. RequestBaseURL rejects injected X-Forwarded-Proto/Host/Prefix.
	req := httptest.NewRequest(http.MethodGet, "http://trusted.local/v1/files", nil)
	req.Host = "trusted.local"
	req.Header.Set("X-Forwarded-Proto", "javascript")
	req.Header.Set("X-Forwarded-Host", "evil.com/path@x")
	req.Header.Set("X-Forwarded-Prefix", "//evil.com")
	c.Request = req
	if got := RequestBaseURL(c); got != "http://trusted.local" {
		t.Fatalf("expected injected forwarded headers to be ignored, got %q", got)
	}
}

func TestDecompressMiddlewareRejectsDecompressionBomb(t *testing.T) {
	gin.SetMode(gin.TestMode)
	prevLimit := maxJSONRequestBodyBytes
	maxJSONRequestBodyBytes = 1024
	defer func() { maxJSONRequestBodyBytes = prevLimit }()

	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	_, _ = gz.Write(bytes.Repeat([]byte("A"), 4096))
	_ = gz.Close()

	router := gin.New()
	router.Use(DecompressMiddleware())
	router.POST("/v1/chat/completions", func(c *gin.Context) {
		var body map[string]any
		if err := decodeRequest(c, &body); err != nil {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": err.Error()})
			return
		}
		c.Status(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(compressed.Bytes()))
	req.Header.Set("Content-Encoding", "gzip")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for oversized gzip payload, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestResponsesThinkingSettingsStreamsThoughtsByDefault(t *testing.T) {
	// Default empty reasoning / empty summary streams live thoughts at Low level without stalling TTFT.
	level, include, explicit, err := responsesThinkingSettings(ResponsesRequest{})
	if err != nil || level != gemini.ThinkingLow || !include || explicit {
		t.Fatalf("empty reasoning: level=%v include=%v explicit=%v err=%v", level, include, explicit, err)
	}

	// Explicit high effort with omitted summary must stream live thoughts instead of dropping them.
	level, include, explicit, err = responsesThinkingSettings(ResponsesRequest{
		Reasoning: json.RawMessage(`{"effort":"high"}`),
	})
	if err != nil || level != gemini.ThinkingHigh || !include || !explicit {
		t.Fatalf("high effort omitted summary: level=%v include=%v explicit=%v err=%v", level, include, explicit, err)
	}

	// Explicit effort="none" or summary="none" disables thought output.
	_, includeNoneEffort, _, err := responsesThinkingSettings(ResponsesRequest{
		Reasoning: json.RawMessage(`{"effort":"none"}`),
	})
	if err != nil || includeNoneEffort {
		t.Fatalf("effort=none should disable thoughts: include=%v err=%v", includeNoneEffort, err)
	}
	_, includeNoneSummary, _, err := responsesThinkingSettings(ResponsesRequest{
		Reasoning: json.RawMessage(`{"effort":"high","summary":"none"}`),
	})
	if err != nil || includeNoneSummary {
		t.Fatalf("summary=none should disable thoughts: include=%v err=%v", includeNoneSummary, err)
	}
}

func TestStreamProjectionToolOpeningFastReleaseVsSuspiciousHold(t *testing.T) {
	bridge := ToolBridge{
		Choice:      "auto",
		Definitions: []ToolDefinition{{Name: "read_file", Parameters: json.RawMessage(`{"type":"object"}`)}},
	}

	// 1. Clean normal opening clause (< 120 bytes, far below 600 bytes) releases immediately after clause boundary.
	cleanProj := newStreamProjection(bridge, true)
	var cleanEmitted []string
	cleanOpening := "QUIC 是一种基于 UDP 构建的现代低延迟传输协议。\n下面继续展开核心原理"
	if err := cleanProj.project(gemini.Event{Kind: gemini.EventText, Delta: cleanOpening, Operation: gemini.SnapshotAppend}, func(ev gemini.Event) error {
		cleanEmitted = append(cleanEmitted, ev.Delta)
		return nil
	}); err != nil {
		t.Fatalf("clean opening project failed: %v", err)
	}
	if len(cleanEmitted) == 0 || !strings.HasPrefix(cleanEmitted[0], "QUIC 是一种基于 UDP") {
		t.Fatalf("expected fast release on clean opening <600B, got emitted=%v held=%q", cleanEmitted, cleanProj.heldText)
	}

	// 2. Suspicious refusal/quota opening stays held instead of leaking before full refusal check.
	suspiciousProj := newStreamProjection(bridge, true)
	var suspiciousEmitted []string
	suspiciousOpening := "抱歉，由于当前对话中工具调用的配额与次数问题，我接下来需要先说明具体限制。"
	if err := suspiciousProj.project(gemini.Event{Kind: gemini.EventText, Delta: suspiciousOpening, Operation: gemini.SnapshotAppend}, func(ev gemini.Event) error {
		suspiciousEmitted = append(suspiciousEmitted, ev.Delta)
		return nil
	}); err != nil {
		t.Fatalf("suspicious opening project failed: %v", err)
	}
	if len(suspiciousEmitted) != 0 || !suspiciousProj.holdOpening {
		t.Fatalf("expected suspicious opening to stay held, got emitted=%v holdOpening=%v", suspiciousEmitted, suspiciousProj.holdOpening)
	}
}

func TestTranscriptPromptSplitsOverMaxLengthWithoutTruncatingTail(t *testing.T) {
	turns := make([]transcriptTurn, 0, 120)
	turns = append(turns, transcriptTurn{Role: "system", Text: "SYSTEM_PROMPT_MARKER"})
	for i := 1; i <= 118; i++ {
		turns = append(turns, transcriptTurn{
			Role: "user",
			Text: fmt.Sprintf("Turn %03d <<<TURN_%03d>>> %s", i, i, strings.Repeat("0123456789", 1000)),
		})
	}
	turns = append(turns, transcriptTurn{Role: "user", Text: "FINAL_USER_INSTRUCTION <<<TURN_FINAL>>>"})
	suffix := "TOOL_PROTOCOL_MARKER"

	prompt, files := transcriptPrompt(turns, suffix, nil)
	if len(files) < 2 {
		t.Fatalf("expected multiple chunked history attachments over MaxPromptLength, got %d", len(files))
	}
	for _, f := range files {
		if len(f.Data) > gemini.MaxAttachmentTextBytes {
			t.Fatalf("attachment %s size %d exceeds MaxAttachmentTextBytes %d", f.FileName, len(f.Data), gemini.MaxAttachmentTextBytes)
		}
	}
	if !strings.Contains(prompt, "<<<TURN_FINAL>>>") {
		t.Fatalf("expected final user instruction to stay directly inline in prompt")
	}
	if !strings.Contains(prompt, "TOOL_PROTOCOL_MARKER") {
		t.Fatalf("expected tool protocol suffix to stay inline in prompt")
	}
	if !strings.HasSuffix(prompt, "<|im_start|>assistant\n") {
		t.Fatalf("expected prompt to end with assistant role header")
	}
	if !strings.Contains(string(files[0].Data), "SYSTEM_PROMPT_MARKER") {
		t.Fatalf("expected earliest system prompt preserved in first history chunk")
	}
}

func TestStreamToolTextEarlyPreservesToolCalls(t *testing.T) {
	prev := streamToolTextEarly.Swap(false)
	defer streamToolTextEarly.Store(prev)

	bridge := ToolBridge{WebSearch: true, Definitions: []ToolDefinition{{
		Name: "lookup",
		Parameters: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"}}}`),
	}}}
	var output strings.Builder
	emit := func(ev gemini.Event) error {
		output.WriteString(ev.Delta)
		return nil
	}
	project := func(p *streamProjection, delta string) {
		t.Helper()
		if err := p.project(gemini.Event{Kind: gemini.EventText, Delta: delta, Operation: gemini.SnapshotAppend}, emit); err != nil {
			t.Fatal(err)
		}
	}

	const opening = "Looking up basil."
	project(newStreamProjection(bridge, false), opening)
	if output.Len() != 0 {
		t.Fatalf("default opening was streamed: %q", output.String())
	}

	streamToolTextEarly.Store(true)
	projection := newStreamProjection(bridge, false)
	project(projection, opening+"\n[Ca")
	if output.String() != opening {
		t.Fatalf("opening output = %q, want %q", output.String(), opening)
	}

	const callTail = "ll:lookup]\n[Arg:name]\n" + "```\nbasil\n```" + "\n[/Arg]\n[/Call]"
	project(projection, callTail)
	if output.String() != opening {
		t.Fatalf("tool invocation leaked into text: %q", output.String())
	}
	_, calls, err := bridge.Parse(opening + "\n[Ca" + callTail)
	if err != nil || len(calls) != 1 || calls[0].Name != "lookup" || string(calls[0].Arguments) != `{"name":"basil"}` {
		t.Fatalf("parsed calls = %+v, err = %v", calls, err)
	}

	for name, guarded := range map[string]ToolBridge{
		"required tool":     {Definitions: bridge.Definitions, Choice: "required"},
		"required search":   {Definitions: bridge.Definitions, WebSearch: true, RequireWebSearch: true},
		"structured output": {Definitions: bridge.Definitions, JSONSchema: json.RawMessage(`{"type":"object"}`)},
	} {
		t.Run(name, func(t *testing.T) {
			output.Reset()
			project(newStreamProjection(guarded, false), opening)
			if output.Len() != 0 {
				t.Fatalf("guarded opening was streamed: %q", output.String())
			}
		})
	}
}
