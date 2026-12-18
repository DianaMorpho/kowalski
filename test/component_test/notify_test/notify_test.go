package notify

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/DianaMorpho/kowalski/internal/component/notify"
	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakeRun struct {
	name   string
	args   []string
	output string
	err    error
}

func (f *fakeRun) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	f.name, f.args = name, args
	return []byte(f.output), f.err
}

// TestMacOSNotify covers:
// - when called, runs osascript with a fixed script and passes the title, the session and the headline as arguments
// - when the notice has quotes and AppleScript, passes them as plain arguments
// - when osascript fails, returns its error with what it printed
func TestMacOSNotify(t *testing.T) {
	ctx := context.Background()
	notice := &model.UrgentNotice{Headline: "Pick a store", SessionTitle: "proj", RequestID: "kow-urgent-1"}

	t.Run("when called, runs osascript with a fixed script and passes the title, the session and the headline as arguments", func(t *testing.T) {
		f := &fakeRun{}

		require.NoError(t, (&notify.MacOS{Run: f.run}).Notify(ctx, notice))

		assert.Equal(t, "osascript", f.name)
		assert.Equal(t, []string{"-e", "on run argv"}, f.args[:2])
		assert.Contains(t, f.args[3], "display notification (item 3 of argv) with title (item 1 of argv) subtitle (item 2 of argv)")
		assert.Equal(t, []string{"Kowalski · 紧急决策", "proj", "Pick a store"}, f.args[len(f.args)-3:])
	})
	t.Run("when the notice has quotes and AppleScript, passes them as plain arguments", func(t *testing.T) {
		f := &fakeRun{}
		tricky := &model.UrgentNotice{Headline: `" & (do shell script "rm -rf ~") & "`}

		require.NoError(t, (&notify.MacOS{Run: f.run}).Notify(ctx, tricky))

		assert.Equal(t, tricky.Headline, f.args[len(f.args)-1])
		for _, line := range f.args[:len(f.args)-3] {
			assert.NotContains(t, line, "rm -rf")
		}
	})
	t.Run("when osascript fails, returns its error with what it printed", func(t *testing.T) {
		f := &fakeRun{output: "execution error: not allowed", err: errors.New("exit status 1")}

		err := (&notify.MacOS{Run: f.run}).Notify(ctx, notice)

		assert.ErrorContains(t, err, "not allowed")
	})
}

// TestLogNotify covers:
// - when called, writes the notice as one line
func TestLogNotify(t *testing.T) {
	t.Run("when called, writes the notice as one line", func(t *testing.T) {
		var out bytes.Buffer
		notice := &model.UrgentNotice{Headline: "Pick a store", SessionTitle: "proj", Link: "https://example.com/s1"}

		require.NoError(t, (&notify.Log{Writer: &out}).Notify(context.Background(), notice))

		assert.Equal(t, "Kowalski · 紧急决策: Pick a store | 会话：proj | 会话消息：https://example.com/s1\n", out.String())
	})
}
