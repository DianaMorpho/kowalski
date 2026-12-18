package service

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/DianaMorpho/kowalski/internal/component/llm"
	"github.com/DianaMorpho/kowalski/internal/pkg/xslices"

	"github.com/DianaMorpho/kowalski/internal/model"
)

type fakeSessionLister struct {
	sessions    []*model.Session
	unreachable []string
	err         error
}

func (l *fakeSessionLister) List(ctx context.Context) ([]*model.Session, []string, error) {
	return l.sessions, l.unreachable, l.err
}

type readResult struct {
	transcript *model.Transcript
	readBytes  int64
	err        error
}

type fakeTranscriptReader struct {
	results   map[string]*readResult
	cursors   map[string]model.TranscriptCursor
	readPaths []string
}

func readKey(session *model.Session) string {
	return cmp.Or(session.TranscriptPath, session.ID)
}

func (r *fakeTranscriptReader) Read(session *model.Session) (*model.Transcript, error) {
	r.readPaths = append(r.readPaths, readKey(session))
	result, ok := r.results[readKey(session)]
	if !ok {
		return &model.Transcript{}, nil
	}
	if result.err != nil {
		return nil, result.err
	}
	return result.transcript, nil
}

func (r *fakeTranscriptReader) ReadSince(session *model.Session, cursor *model.TranscriptCursor) (*model.Transcript, error) {
	r.cursors[readKey(session)] = *cursor
	result, ok := r.results[readKey(session)]
	if !ok {
		return &model.Transcript{}, nil
	}
	if result.err != nil {
		return nil, result.err
	}
	cursor.Advance(cursor.Offset, result.readBytes)
	cursor.TakeTitle(result.transcript.Title)
	return result.transcript, nil
}

type fakeTurnSendReader struct {
	transcripts map[string]*model.Transcript
	sendMap     map[string][]*model.TurnSend
	errors      map[string]error
	cursors     map[string]model.TranscriptCursor
}

func newFakeTurnSendReader() *fakeTurnSendReader {
	return &fakeTurnSendReader{
		transcripts: map[string]*model.Transcript{},
		sendMap:     map[string][]*model.TurnSend{},
		errors:      map[string]error{},
		cursors:     map[string]model.TranscriptCursor{},
	}
}

func (r *fakeTurnSendReader) Read(session *model.Session) (*model.Transcript, error) {
	transcript, ok := r.transcripts[session.ID]
	if !ok {
		return &model.Transcript{}, nil
	}
	return transcript, nil
}

func (r *fakeTurnSendReader) ReadSince(session *model.Session, cursor *model.TranscriptCursor) (*model.TurnSendBatch, error) {
	r.cursors[session.ID] = *cursor
	if err := r.errors[session.ID]; err != nil {
		return nil, err
	}
	batch := &model.TurnSendBatch{StartOffset: cursor.Offset, EndOffset: cursor.Offset, Sends: []*model.TurnSend{}}
	for _, send := range r.sendMap[session.ID] {
		if send.EndOffset > cursor.Offset {
			batch.Sends = append(batch.Sends, send)
			batch.EndOffset = send.EndOffset
		}
	}
	return batch, nil
}

type fakeInboxRepo struct {
	receivedMap    map[string][]*model.ReceivedMessage
	sentMap        map[string][]*model.SessionMessage
	addErr         error
	readErrors     map[string]error
	listErr        error
	listSessionIDs []string
}

func newFakeInboxRepo() *fakeInboxRepo {
	return &fakeInboxRepo{
		receivedMap: map[string][]*model.ReceivedMessage{},
		sentMap:     map[string][]*model.SessionMessage{},
		readErrors:  map[string]error{},
	}
}

func (r *fakeInboxRepo) AddReceived(ctx context.Context, message *model.ReceivedMessage) error {
	if r.addErr != nil {
		return r.addErr
	}
	r.receivedMap[message.SessionID] = append(r.receivedMap[message.SessionID], message)
	return nil
}

func (r *fakeInboxRepo) LastHumanMessageAt(ctx context.Context, sessionID string) (time.Time, error) {
	var last time.Time
	for _, message := range r.receivedMap[sessionID] {
		if message.Sender != model.SenderBot && message.At.After(last) {
			last = message.At
		}
	}
	return last, nil
}

func (r *fakeInboxRepo) AddSent(ctx context.Context, sessionID string, messages []*model.SessionMessage) error {
	if r.addErr != nil {
		return r.addErr
	}
	r.sentMap[sessionID] = append(r.sentMap[sessionID], messages...)
	return nil
}

func (r *fakeInboxRepo) ReadSince(ctx context.Context, session *model.Session, cursor *model.TranscriptCursor) (*model.Transcript, error) {
	if err := r.readErrors[session.ID]; err != nil {
		return nil, err
	}
	transcript := &model.Transcript{
		HumanMessages:        []*model.HumanMessage{},
		BotMessages:          []*model.BotMessage{},
		SessionMessages:      []*model.SessionMessage{},
		SystemMessages:       []*model.Message{},
		ExternalMessageIDMap: map[string]string{},
	}
	received := r.receivedMap[session.ID]
	for _, m := range received[min(cursor.InboxOffset, int64(len(received))):] {
		if m.Sender == model.SenderBot {
			transcript.BotMessages = append(transcript.BotMessages, &model.BotMessage{Message: m.Message, SenderOpenID: m.SenderOpenID})
			continue
		}
		transcript.HumanMessages = append(transcript.HumanMessages, &model.HumanMessage{Message: m.Message, SenderOpenID: m.SenderOpenID})
	}
	cursor.AdvanceInbox(int64(len(received)))
	return transcript, nil
}

func (r *fakeInboxRepo) ListRecordedSends(ctx context.Context, session *model.Session) ([]*model.SessionMessage, error) {
	r.listSessionIDs = append(r.listSessionIDs, session.ID)
	if r.listErr != nil {
		return nil, r.listErr
	}
	return r.sentMap[session.ID], nil
}

type fakeAsker struct {
	answer  string
	reply   func(prompt string) string
	err     error
	prompt  string
	prompts []string
	schema  json.RawMessage
	// scopes are the call scopes of the calls' contexts, which say what each call was about.
	scopes []llm.CallScope
}

// Ask refuses a schema that strict structured outputs (OpenAI strict mode, codex exec --output-schema) would refuse.
func (a *fakeAsker) Ask(ctx context.Context, prompt string, schema json.RawMessage, out any) error {
	a.prompt, a.schema = prompt, schema
	a.prompts = append(a.prompts, prompt)
	a.scopes = append(a.scopes, llm.CallScopeFrom(ctx))
	if a.err != nil {
		return a.err
	}
	var node map[string]any
	if err := json.Unmarshal(schema, &node); err != nil {
		return err
	}
	if err := checkStrictSchema("schema", node); err != nil {
		return err
	}
	answer := a.answer
	if a.reply != nil {
		answer = a.reply(prompt)
	}
	return json.Unmarshal([]byte(answer), out)
}

// checkStrictSchema checks that every object in the schema allows no other properties and requires all of its own, and
// that no enum offers an empty string, which Gemini refuses.
func checkStrictSchema(path string, node map[string]any) error {
	if enum, found := node["enum"].([]any); found && slices.Contains(enum, any("")) {
		return fmt.Errorf("%s: enum offers an empty string", path)
	}
	if node["type"] == "object" {
		properties, _ := node["properties"].(map[string]any)
		if node["additionalProperties"] != false {
			return fmt.Errorf("%s: additionalProperties is not false", path)
		}
		required, _ := node["required"].([]any)
		requiredNames := make([]string, 0, len(required))
		for _, name := range required {
			requiredNames = append(requiredNames, fmt.Sprint(name))
		}
		if !slices.Equal(slices.Sorted(maps.Keys(properties)), slices.Sorted(slices.Values(requiredNames))) {
			return fmt.Errorf("%s: required %v is not every property", path, requiredNames)
		}
		for name, property := range properties {
			if err := checkStrictSchema(path+"."+name, property.(map[string]any)); err != nil {
				return err
			}
		}
	}
	if items, found := node["items"].(map[string]any); found {
		return checkStrictSchema(path+"[]", items)
	}
	return nil
}

func (a *fakeAsker) AskText(ctx context.Context, prompt string) (string, error) {
	a.prompt = prompt
	a.prompts = append(a.prompts, prompt)
	a.scopes = append(a.scopes, llm.CallScopeFrom(ctx))
	if a.err != nil {
		return "", a.err
	}
	if a.reply != nil {
		return a.reply(prompt), nil
	}
	return a.answer, nil
}

type fakeMessageRepo struct {
	known           []*model.KnownSession
	messages        map[string]bool
	cursors         map[string]*model.TranscriptCursor
	saveErrors      map[string]error
	humanMessages   []*model.HumanMessage
	botMessages     []*model.BotMessage
	sessionMessages []*model.SessionMessage
	notesQuery      *model.NotesMessageQuery
}

func newFakeMessageRepo() *fakeMessageRepo {
	return &fakeMessageRepo{
		messages:   map[string]bool{},
		cursors:    map[string]*model.TranscriptCursor{},
		saveErrors: map[string]error{},
	}
}

func (r *fakeMessageRepo) SaveSync(ctx context.Context, cursor *model.TranscriptCursor, transcript *model.Transcript) (*model.SessionSync, error) {
	if err := r.saveErrors[cursor.SessionID]; err != nil {
		return nil, err
	}
	sync := &model.SessionSync{SessionID: cursor.SessionID}
	for _, m := range transcript.HumanMessages {
		if key := cursor.SessionID + "/" + m.ID; !r.messages[key] {
			r.messages[key] = true
			r.humanMessages = append(r.humanMessages, m)
			sync.NewHuman++
		}
	}
	for _, m := range transcript.BotMessages {
		if key := cursor.SessionID + "/" + m.ID; !r.messages[key] {
			r.messages[key] = true
			r.botMessages = append(r.botMessages, m)
			sync.NewBot++
		}
	}
	for _, m := range transcript.SessionMessages {
		if key := cursor.SessionID + "/" + m.ID; !r.messages[key] {
			r.messages[key] = true
			r.sessionMessages = append(r.sessionMessages, m)
			sync.NewSession++
		}
	}
	saved := *cursor
	r.cursors[cursor.SessionID] = &saved
	return sync, nil
}

func (r *fakeMessageRepo) GetCursor(ctx context.Context, sessionID string) (*model.TranscriptCursor, error) {
	cursor, ok := r.cursors[sessionID]
	if !ok {
		return nil, model.ErrNotFound
	}
	loaded := *cursor
	return &loaded, nil
}

func (r *fakeMessageRepo) LatestHumanMessageTimes(ctx context.Context) (map[string]time.Time, error) {
	timeMap := map[string]time.Time{}
	for _, m := range r.humanMessages {
		if m.At.After(timeMap[m.SessionID]) {
			timeMap[m.SessionID] = m.At
		}
	}
	return timeMap, nil
}

func (r *fakeMessageRepo) LastHumanMessageBefore(ctx context.Context, sessionID string, before time.Time) (*model.HumanMessage, error) {
	var last *model.HumanMessage
	for _, m := range r.humanMessages {
		if m.SessionID == sessionID && m.At.Before(before) && (last == nil || !m.At.Before(last.At)) {
			last = m
		}
	}
	if last == nil {
		return nil, model.ErrNotFound
	}
	return last, nil
}

func (r *fakeMessageRepo) LastReceivedMessageBefore(ctx context.Context, sessionID string, before time.Time) (*model.Message, error) {
	received := xslices.Map(r.humanMessages, func(m *model.HumanMessage) *model.Message { return &m.Message })
	received = append(received, xslices.Map(r.botMessages, func(m *model.BotMessage) *model.Message { return &m.Message })...)
	var last *model.Message
	for _, m := range received {
		if m.SessionID == sessionID && m.At.Before(before) && (last == nil || !m.At.Before(last.At)) {
			last = m
		}
	}
	if last == nil {
		return nil, model.ErrNotFound
	}
	return last, nil
}

func (r *fakeMessageRepo) GetSessionMessage(ctx context.Context, sessionID, messageID string) (*model.SessionMessage, error) {
	for _, m := range r.sessionMessages {
		if m.SessionID == sessionID && m.ID == messageID {
			return m, nil
		}
	}
	return nil, model.ErrNotFound
}

func (r *fakeMessageRepo) LastFinalSessionMessage(ctx context.Context, sessionID string) (*model.SessionMessage, error) {
	var last *model.SessionMessage
	for _, m := range r.sessionMessages {
		if m.SessionID == sessionID && slices.Contains(model.FinalResponseKinds(), m.ResponseKind) && (last == nil || !m.At.Before(last.At)) {
			last = m
		}
	}
	if last == nil {
		return nil, model.ErrNotFound
	}
	return last, nil
}

func (r *fakeMessageRepo) ListLastFinalSessionMessages(ctx context.Context, sessionID string, limit int) ([]*model.SessionMessage, error) {
	finals := xslices.Filter(r.sessionMessages, func(m *model.SessionMessage) bool {
		return m.SessionID == sessionID && model.IsFinalResponseKind(m.ResponseKind)
	})
	slices.SortStableFunc(finals, func(a, b *model.SessionMessage) int { return a.At.Compare(b.At) })
	return finals[max(0, len(finals)-limit):], nil
}

func (r *fakeMessageRepo) LastUserActionSessionMessage(ctx context.Context, sessionID string) (*model.SessionMessage, error) {
	var last *model.SessionMessage
	for _, m := range r.sessionMessages {
		if m.SessionID == sessionID && slices.Contains(model.DecisionItemNeeds(), m.Needs) && (last == nil || !m.At.Before(last.At)) {
			last = m
		}
	}
	if last == nil {
		return nil, model.ErrNotFound
	}
	return last, nil
}

func (r *fakeMessageRepo) ListMessagesUpTo(ctx context.Context, message *model.SessionMessage, limit int) ([]*model.Message, error) {
	history := []*model.Message{}
	for _, m := range r.listMessages() {
		if m.SessionID == message.SessionID && (m.At.Before(message.At) || (m.At.Equal(message.At) && m.ID <= message.ID)) {
			history = append(history, m)
		}
	}
	slices.SortStableFunc(history, func(a, b *model.Message) int { return a.At.Compare(b.At) })
	if len(history) > limit {
		history = history[len(history)-limit:]
	}
	return history, nil
}

func (r *fakeMessageRepo) listMessages() []*model.Message {
	messages := []*model.Message{}
	for _, m := range r.humanMessages {
		messages = append(messages, &m.Message)
	}
	for _, m := range r.sessionMessages {
		messages = append(messages, &m.Message)
	}
	return messages
}

func (r *fakeMessageRepo) ListNewestMessages(ctx context.Context, sessionID string, limit int) ([]*model.Message, error) {
	messages := append(r.listMessages(), xslices.Map(r.botMessages, func(m *model.BotMessage) *model.Message { return &m.Message })...)
	messages = xslices.Filter(messages, func(m *model.Message) bool { return m.SessionID == sessionID })
	slices.SortFunc(messages, func(a, b *model.Message) int { return a.Position().Compare(b.Position()) })
	return messages[max(0, len(messages)-limit):], nil
}

func (r *fakeMessageRepo) ListKnownSessions(ctx context.Context) ([]*model.KnownSession, error) {
	return r.known, nil
}

func (r *fakeMessageRepo) ListMessageWindow(ctx context.Context, window *model.MessageWindow) ([]*model.Message, error) {
	messages := append(r.listMessages(), xslices.Map(r.botMessages, func(m *model.BotMessage) *model.Message { return &m.Message })...)
	messages = xslices.Filter(messages, func(m *model.Message) bool { return m.SessionID == window.SessionID })
	slices.SortFunc(messages, func(a, b *model.Message) int { return a.Position().Compare(b.Position()) })
	if window.AroundMessageID == "" {
		return messages[max(0, len(messages)-window.Before):], nil
	}
	at := slices.IndexFunc(messages, func(m *model.Message) bool { return m.ID == window.AroundMessageID })
	if at < 0 {
		return nil, model.ErrNotFound
	}
	return messages[max(0, at-window.Before):min(len(messages), at+1+window.After)], nil
}

func (r *fakeMessageRepo) ListNotesMessages(ctx context.Context, query *model.NotesMessageQuery) ([]*model.Message, error) {
	r.notesQuery = query
	selected := xslices.Filter(r.listMessages(), func(m *model.Message) bool {
		return slices.Contains(query.SessionIDs, m.SessionID) && m.Position().Compare(query.After) > 0
	})
	slices.SortFunc(selected, func(a, b *model.Message) int { return a.Position().Compare(b.Position()) })
	return selected[:min(len(selected), query.Limit)], nil
}

type fakeClassifyCursorRepo struct {
	cursorMap map[string]*model.ClassifyCursor
	saveErr   error
	saves     int
}

func newFakeClassifyCursorRepo() *fakeClassifyCursorRepo {
	return &fakeClassifyCursorRepo{cursorMap: map[string]*model.ClassifyCursor{}}
}

func (r *fakeClassifyCursorRepo) ListBySessions(ctx context.Context, sessionIDs ...string) ([]*model.ClassifyCursor, error) {
	return xslices.FilterMap(sessionIDs, func(id string) (*model.ClassifyCursor, bool) {
		cursor, ok := r.cursorMap[id]
		return cursor, ok
	}), nil
}

func (r *fakeClassifyCursorRepo) Save(ctx context.Context, cursors ...*model.ClassifyCursor) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	r.saves++
	for _, cursor := range cursors {
		r.cursorMap[cursor.SessionID] = cursor
	}
	return nil
}

type fakeGradeRepo struct {
	messages []*model.SessionMessage
	grades   map[string]*model.Grade
	saveErr  error
}

func newFakeGradeRepo(messages ...*model.SessionMessage) *fakeGradeRepo {
	return &fakeGradeRepo{messages: messages, grades: map[string]*model.Grade{}}
}

func (r *fakeGradeRepo) Save(ctx context.Context, grades []*model.Grade) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	for _, grade := range grades {
		key := grade.SessionID + "/" + grade.MessageID
		if _, ok := r.grades[key]; !ok {
			r.grades[key] = grade
		}
	}
	return nil
}

func (r *fakeGradeRepo) ListUngraded(ctx context.Context, limit int) ([]*model.SessionMessage, error) {
	ungraded := slices.DeleteFunc(slices.Clone(r.messages), func(m *model.SessionMessage) bool {
		_, graded := r.grades[m.SessionID+"/"+m.ID]
		return graded
	})
	slices.SortStableFunc(ungraded, func(a, b *model.SessionMessage) int { return b.At.Compare(a.At) })
	if limit > 0 && len(ungraded) > limit {
		ungraded = ungraded[:limit]
	}
	return ungraded, nil
}

func (r *fakeGradeRepo) CountUngraded(ctx context.Context) (int, error) {
	ungraded, err := r.ListUngraded(ctx, 0)
	return len(ungraded), err
}

type fakeOpenIDReader struct {
	openIDs  *model.KnownOpenIDs
	err      error
	userRead string
}

func (r *fakeOpenIDReader) Read(userOpenID string) (*model.KnownOpenIDs, error) {
	r.userRead = userOpenID
	return r.openIDs, r.err
}

type fakeGradeRuleLoader struct {
	rules []*model.GradeRule
	err   error
}

func (l *fakeGradeRuleLoader) Load() ([]*model.GradeRule, error) {
	return l.rules, l.err
}

type fakeDecisionItemRepo struct {
	items          map[string]*model.DecisionItem
	gradedMessages []*model.GradedMessage
	gradedQuery    *model.GradedMessageQuery
	saveErr        error
}

func newFakeDecisionItemRepo(gradedMessages ...*model.GradedMessage) *fakeDecisionItemRepo {
	return &fakeDecisionItemRepo{items: map[string]*model.DecisionItem{}, gradedMessages: gradedMessages}
}

func (r *fakeDecisionItemRepo) Save(ctx context.Context, items []*model.DecisionItem) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	for _, item := range items {
		saved := *item
		r.items[item.SessionID+"/"+item.MessageID] = &saved
	}
	return nil
}

func (r *fakeDecisionItemRepo) SaveSummary(ctx context.Context, summary *model.DecisionSummary) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	item, ok := r.items[summary.SessionID+"/"+summary.MessageID]
	if !ok {
		return model.ErrNotFound
	}
	item.Summary = summary
	return nil
}

func (r *fakeDecisionItemRepo) ListByStatus(ctx context.Context, status string) ([]*model.DecisionItem, error) {
	items := []*model.DecisionItem{}
	for _, item := range r.items {
		if item.Status == status {
			loaded := *item
			items = append(items, &loaded)
		}
	}
	slices.SortFunc(items, func(a, b *model.DecisionItem) int { return b.MessageAt.Compare(a.MessageAt) })
	return items, nil
}

func (r *fakeDecisionItemRepo) Get(ctx context.Context, sessionID, messageID string) (*model.DecisionItem, error) {
	item, ok := r.items[sessionID+"/"+messageID]
	if !ok {
		return nil, model.ErrNotFound
	}
	loaded := *item
	return &loaded, nil
}

func (r *fakeDecisionItemRepo) FindByMessageID(ctx context.Context, messageID string) (*model.DecisionItem, error) {
	for _, item := range r.items {
		if item.MessageID == messageID {
			loaded := *item
			return &loaded, nil
		}
	}
	return nil, model.ErrNotFound
}

func (r *fakeDecisionItemRepo) ListGradedMessages(ctx context.Context, query *model.GradedMessageQuery) ([]*model.GradedMessage, error) {
	r.gradedQuery = query
	return xslices.Filter(r.gradedMessages, func(graded *model.GradedMessage) bool {
		_, hasItem := r.items[graded.Message.SessionID+"/"+graded.Message.ID]
		return slices.Contains(query.Needs, graded.Needs) && !(query.WithoutDecisionItem && hasItem)
	}), nil
}

type fakeNotesStore struct {
	fileMap     map[string]string
	diffMap     map[string]string
	writes      []*model.NoteFile
	messages    []string
	archived    []string
	index       string
	beforeWrite func(slug string)
	writeErr    error
	readErr     error
	missing     bool
	inits       int
}

func newFakeNotesStore() *fakeNotesStore {
	return &fakeNotesStore{fileMap: map[string]string{}, diffMap: map[string]string{}}
}

func (s *fakeNotesStore) Init(ctx context.Context) error {
	s.inits++
	s.missing = false
	return nil
}

func (s *fakeNotesStore) Initialized() bool { return !s.missing }

func (s *fakeNotesStore) Root() string { return "/vault" }

func (s *fakeNotesStore) Path(slug string) string { return "/vault/directions/" + slug + ".md" }

func (s *fakeNotesStore) Exists(slug string) bool {
	_, found := s.fileMap[slug]
	return found
}

func (s *fakeNotesStore) Read(ctx context.Context, slug string) (*model.NoteFile, error) {
	if s.readErr != nil {
		return nil, s.readErr
	}
	text, found := s.fileMap[slug]
	if !found {
		return nil, model.ErrNotFound
	}
	return model.ParseNoteFile(text), nil
}

func (s *fakeNotesStore) Write(ctx context.Context, slug string, file *model.NoteFile, message string) error {
	if s.beforeWrite != nil {
		s.beforeWrite(slug)
	}
	if s.writeErr != nil {
		return s.writeErr
	}
	current, found := s.fileMap[slug]
	if (found && model.NoteRevision(current) != file.Revision) || (!found && file.Revision != "") {
		return model.ErrNoteChanged
	}
	s.fileMap[slug] = file.Text()
	s.writes = append(s.writes, file)
	s.messages = append(s.messages, message)
	return nil
}

func (s *fakeNotesStore) Archive(ctx context.Context, slug string) error {
	s.archived = append(s.archived, slug)
	delete(s.fileMap, slug)
	return nil
}

func (s *fakeNotesStore) WriteIndex(ctx context.Context, text string) error {
	s.index = text
	return nil
}

func (s *fakeNotesStore) ManualDiff(ctx context.Context, slug string) (string, error) {
	return s.diffMap[slug], nil
}

func (s *fakeNotesStore) ListHistory(ctx context.Context, slug string, limit int) ([]*model.NoteCommit, error) {
	return []*model.NoteCommit{{Hash: "abc123", Subject: "Update the notes", ByKowalski: true}}, nil
}

func (s *fakeNotesStore) ShowDiff(ctx context.Context, slug, commitHash string) (string, error) {
	return "diff of " + commitHash, nil
}

type fakeNoteCommentRepo struct {
	stored []*model.NoteComment
}

func (r *fakeNoteCommentRepo) Create(ctx context.Context, comment *model.NoteComment) error {
	comment.ID = int64(len(r.stored) + 1)
	copied := *comment
	r.stored = append(r.stored, &copied)
	return nil
}

func (r *fakeNoteCommentRepo) Update(ctx context.Context, comment *model.NoteComment) error {
	for i, stored := range r.stored {
		if stored.ID == comment.ID {
			copied := *comment
			r.stored[i] = &copied
			return nil
		}
	}
	return model.ErrNotFound
}

func (r *fakeNoteCommentRepo) UpdateOpenBody(ctx context.Context, comment *model.NoteComment) error {
	stored, err := r.openComment(comment.ID)
	if err != nil {
		return err
	}
	stored.Body = comment.Body
	return nil
}

func (r *fakeNoteCommentRepo) DeleteOpen(ctx context.Context, id int64) error {
	if _, err := r.openComment(id); err != nil {
		return err
	}
	r.stored = xslices.Filter(r.stored, func(stored *model.NoteComment) bool { return stored.ID != id })
	return nil
}

func (r *fakeNoteCommentRepo) openComment(id int64) (*model.NoteComment, error) {
	stored, found := xslices.Find(r.stored, func(stored *model.NoteComment) bool { return stored.ID == id })
	switch {
	case !found:
		return nil, model.ErrNotFound
	case !stored.IsOpen():
		return nil, model.ErrCommentResolved
	}
	return stored, nil
}

func (r *fakeNoteCommentRepo) Get(ctx context.Context, id int64) (*model.NoteComment, error) {
	for _, stored := range r.stored {
		if stored.ID == id {
			copied := *stored
			return &copied, nil
		}
	}
	return nil, model.ErrNotFound
}

func (r *fakeNoteCommentRepo) ListOpen(ctx context.Context, directionID int64) ([]*model.NoteComment, error) {
	list, _ := r.List(ctx, directionID)
	return xslices.Filter(list, (*model.NoteComment).IsOpen), nil
}

func (r *fakeNoteCommentRepo) List(ctx context.Context, directionID int64) ([]*model.NoteComment, error) {
	return xslices.FilterMap(r.stored, func(stored *model.NoteComment) (*model.NoteComment, bool) {
		copied := *stored
		return &copied, stored.DirectionID == directionID
	}), nil
}

type fakeUrgentNotifier struct {
	notices []*model.UrgentNotice
	err     error
}

func (n *fakeUrgentNotifier) Notify(ctx context.Context, notice *model.UrgentNotice) error {
	if n.err != nil {
		return n.err
	}
	n.notices = append(n.notices, notice)
	return nil
}

type fakeHookSessionReader struct {
	session model.HookSession
}

func (r *fakeHookSessionReader) Read() model.HookSession {
	return r.session
}

type fakeSendCommandReader struct {
	values  []string
	command string
	sends   []*model.SessionMessage
	sent    []*model.SessionMessage
	call    *model.ShellCall
}

func (r *fakeSendCommandReader) ListSendNeeds(command string) []string {
	r.command = command
	return r.values
}

func (r *fakeSendCommandReader) ListSends(command string) []*model.SessionMessage {
	return r.sends
}

func (r *fakeSendCommandReader) ListSentMessages(call *model.ShellCall) []*model.SessionMessage {
	r.call = call
	return r.sent
}

type fakeHeadlessResults struct {
	resultMap map[string]*model.HeadlessResult
	errMap    map[string]error
	calls     []string
}

func newFakeHeadlessResults() *fakeHeadlessResults {
	return &fakeHeadlessResults{resultMap: map[string]*model.HeadlessResult{}, errMap: map[string]error{}}
}

func (r *fakeHeadlessResults) Result(ctx context.Context, headlessID string) (*model.HeadlessResult, error) {
	r.calls = append(r.calls, headlessID)
	if err := r.errMap[headlessID]; err != nil {
		return nil, err
	}
	if result, ok := r.resultMap[headlessID]; ok {
		return result, nil
	}
	return &model.HeadlessResult{}, nil
}

type fakeSessionController struct {
	replyErr   error
	startErr   error
	replies    [][]string
	starts     []*model.SessionStart
	prompts    []string
	started    *model.StartedSession
	onStarting func()
}

func (c *fakeSessionController) Reply(ctx context.Context, headlessID, text string) (*model.ReplyReceipt, error) {
	c.replies = append(c.replies, []string{headlessID, text})
	if c.replyErr != nil {
		return nil, c.replyErr
	}
	return &model.ReplyReceipt{SessionID: headlessID, TriggerID: "trg_reply"}, nil
}

func (c *fakeSessionController) Start(ctx context.Context, start *model.SessionStart, prompt string) (*model.StartedSession, error) {
	c.starts = append(c.starts, start)
	c.prompts = append(c.prompts, prompt)
	if c.startErr != nil {
		return nil, c.startErr
	}
	if c.started != nil {
		return c.started, nil
	}
	return &model.StartedSession{SessionID: "new-session", HeadlessID: "hl_new", TriggerID: "trg_start"}, nil
}

type fakeStartedSessionRepo struct {
	saved   []*model.StartedSession
	saveErr error
	listErr error
}

func (r *fakeStartedSessionRepo) Save(ctx context.Context, session *model.StartedSession) error {
	if r.saveErr != nil {
		return r.saveErr
	}
	r.saved = append(r.saved, session)
	return nil
}

func (r *fakeStartedSessionRepo) ListSessionIDs(ctx context.Context) ([]string, error) {
	if r.listErr != nil {
		return nil, r.listErr
	}
	return xslices.Map(r.saved, func(session *model.StartedSession) string { return session.SessionID }), nil
}
