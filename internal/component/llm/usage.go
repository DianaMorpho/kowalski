package llm

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// estimatedBytesPerToken and estimatedCJKRunesPerToken are how much text one token holds, for calls whose LLM
	// reports no usage: about four bytes of English, and one and a half Chinese, Japanese or Korean characters.
	estimatedBytesPerToken    = 4
	estimatedCJKRunesPerToken = 1.5
)

// Usage is the tokens one call used, as the CLI or endpoint reported them, or as estimated from the text.
type Usage struct {
	// Model is the model that answered, empty when the answer does not say.
	Model string
	// InputTokens leaves out the input read from or written to the prompt cache.
	InputTokens       int64
	OutputTokens      int64
	CacheReadTokens   int64
	CacheCreateTokens int64
	// ReportedCostUSD is the cost the CLI reported itself, 0 when it reported none.
	ReportedCostUSD float64
	// Estimated marks usage estimated from the prompt and the answer, because the LLM reported none.
	Estimated bool
}

// Call is one call to the LLM as it ended, failed calls included.
type Call struct {
	CLI CLI
	// Model is the model that answered, else the one the client asks for; empty when neither is known.
	Model    string
	Usage    Usage
	Duration time.Duration
	Err      error
}

// CallObserver learns of each call a client made once it ended.
type CallObserver interface {
	ObserveCall(ctx context.Context, call *Call)
}

// CallScope is what a call is about: a direction, a session, both or neither.
type CallScope struct {
	DirectionID int64
	SessionID   string
}

type callScopeKey struct{}

// WithCallScope returns a context whose calls are about the scope.
func WithCallScope(ctx context.Context, scope CallScope) context.Context {
	return context.WithValue(ctx, callScopeKey{}, scope)
}

// CallScopeFrom returns the scope WithCallScope gave the context, empty when none.
func CallScopeFrom(ctx context.Context) CallScope {
	scope, _ := ctx.Value(callScopeKey{}).(CallScope)
	return scope
}

// EstimateUsage estimates the tokens of a call whose LLM reported none from its prompt and its answer.
func EstimateUsage(prompt, answer string) Usage {
	return Usage{InputTokens: estimateTokens(prompt), OutputTokens: estimateTokens(answer), Estimated: true}
}

func estimateTokens(text string) int64 {
	cjkRunes, otherBytes := 0, 0
	for _, r := range text {
		if isCJK(r) {
			cjkRunes++
		} else {
			otherBytes += utf8.RuneLen(r)
		}
	}
	tokens := float64(cjkRunes)/estimatedCJKRunesPerToken + float64(otherBytes)/estimatedBytesPerToken
	return int64(tokens + 0.999)
}

func isCJK(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// startedCall is a call under way, which tells the observer about itself when it ends.
type startedCall struct {
	observer CallObserver
	cli      CLI
	model    string
	prompt   string
	at       time.Time
}

func startCall(observer CallObserver, cli CLI, model, prompt string) *startedCall {
	return &startedCall{observer: observer, cli: cli, model: model, prompt: prompt, at: time.Now()}
}

// end tells the observer about the call with what env, nil when nothing was read, reported; a call whose LLM reported no
// usage counts the usage estimated from its prompt and answer.
func (c *startedCall) end(ctx context.Context, env *parsedEnvelope, err error) {
	if c.observer == nil {
		return
	}
	call := &Call{CLI: c.cli, Duration: time.Since(c.at), Err: err, Usage: EstimateUsage(c.prompt, "")}
	if env != nil {
		call.Usage = EstimateUsage(c.prompt, env.text)
	}
	if env != nil && env.usage != nil {
		call.Usage = *env.usage
	}
	call.Model = cmp.Or(call.Usage.Model, c.model)
	c.observer.ObserveCall(ctx, call)
}

type claudeUsage struct {
	InputTokens              int64 `json:"input_tokens"`
	OutputTokens             int64 `json:"output_tokens"`
	CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
}

type claudeModelUsage struct {
	InputTokens              int64   `json:"inputTokens"`
	OutputTokens             int64   `json:"outputTokens"`
	CacheReadInputTokens     int64   `json:"cacheReadInputTokens"`
	CacheCreationInputTokens int64   `json:"cacheCreationInputTokens"`
	CostUSD                  float64 `json:"costUSD"`
}

func (u *claudeModelUsage) tokens() int64 {
	return u.InputTokens + u.OutputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
}

// toUsage takes the model that cost the most as the model of the call, when claude ran more than one.
func (u *claudeUsage) toUsage(costUSD float64, modelUsage map[string]*claudeModelUsage) *Usage {
	if u == nil {
		return nil
	}
	usage := &Usage{
		InputTokens:       u.InputTokens,
		OutputTokens:      u.OutputTokens,
		CacheReadTokens:   u.CacheReadInputTokens,
		CacheCreateTokens: u.CacheCreationInputTokens,
		ReportedCostUSD:   costUSD,
	}
	models := slices.Sorted(maps.Keys(modelUsage))
	slices.SortStableFunc(models, func(a, b string) int {
		return cmp.Or(cmp.Compare(modelUsage[b].CostUSD, modelUsage[a].CostUSD), cmp.Compare(modelUsage[b].tokens(), modelUsage[a].tokens()))
	})
	if len(models) > 0 {
		usage.Model = models[0]
	}
	return usage
}

// agyUsage counts the input read from the cache within input_tokens, and the thinking within output_tokens.
type agyUsage struct {
	InputTokens     int64 `json:"input_tokens"`
	OutputTokens    int64 `json:"output_tokens"`
	CacheReadTokens int64 `json:"cache_read_tokens"`
}

func (u *agyUsage) toUsage() *Usage {
	if u == nil {
		return nil
	}
	return &Usage{
		InputTokens:     max(0, u.InputTokens-u.CacheReadTokens),
		OutputTokens:    u.OutputTokens,
		CacheReadTokens: u.CacheReadTokens,
	}
}

// cursorUsage counts the input read from and written to the cache within inputTokens, and the reasoning within
// outputTokens.
type cursorUsage struct {
	InputTokens      int64 `json:"inputTokens"`
	OutputTokens     int64 `json:"outputTokens"`
	CacheReadTokens  int64 `json:"cacheReadTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens"`
}

func (u *cursorUsage) toUsage() *Usage {
	if u == nil {
		return nil
	}
	return &Usage{
		InputTokens:       max(0, u.InputTokens-u.CacheReadTokens-u.CacheWriteTokens),
		OutputTokens:      u.OutputTokens,
		CacheReadTokens:   u.CacheReadTokens,
		CacheCreateTokens: u.CacheWriteTokens,
	}
}

// openAIUsage counts the input read from the cache within prompt_tokens.
type openAIUsage struct {
	PromptTokens        int64 `json:"prompt_tokens"`
	CompletionTokens    int64 `json:"completion_tokens"`
	PromptTokensDetails struct {
		CachedTokens int64 `json:"cached_tokens"`
	} `json:"prompt_tokens_details"`
}

func (u *openAIUsage) toUsage(model string) *Usage {
	if u == nil {
		return nil
	}
	cached := u.PromptTokensDetails.CachedTokens
	return &Usage{
		Model:           model,
		InputTokens:     max(0, u.PromptTokens-cached),
		OutputTokens:    u.CompletionTokens,
		CacheReadTokens: cached,
	}
}

// codexEvent is one line codex exec --json prints; a turn.completed event carries the turn's usage, which counts the
// input read from the cache within input_tokens.
type codexEvent struct {
	Type  string `json:"type"`
	Usage *struct {
		InputTokens       int64 `json:"input_tokens"`
		CachedInputTokens int64 `json:"cached_input_tokens"`
		OutputTokens      int64 `json:"output_tokens"`
	} `json:"usage"`
}

const codexTurnCompleted = "turn.completed"
