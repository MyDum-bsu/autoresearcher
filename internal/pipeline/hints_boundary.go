package pipeline

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"syscall"
	"time"
)

const (
	hintLog   = "hints.jsonl"
	hintInbox = proofDir + "/hints_inbox.json"
	hintACK   = proofDir + "/hints_ack.jsonl"
)

// HintContext identifies the evidence the author was looking at when queuing a hint.
type HintContext struct {
	Stage          int    `json:"stage,omitempty"`
	DeclarationID  string `json:"declaration_id,omitempty"`
	Anchor         string `json:"anchor,omitempty"`
	RevisionSHA256 string `json:"revision_sha256,omitempty"`
}

// HintEvent is the on-disk contract shared by the controller and Studio.
// Only queued records carry prose and context; lifecycle records refer to them by ID.
type HintEvent struct {
	HintID     string       `json:"hint_id"`
	Status     string       `json:"status"`
	ActorLogin string       `json:"actor_login,omitempty"`
	Body       string       `json:"body,omitempty"`
	Wave       int          `json:"wave"`
	Timestamp  string       `json:"ts_utc"`
	Context    *HintContext `json:"context,omitempty"`
}

func readHintLines(root *os.Root, name string) ([]HintEvent, error) {
	b, err := read(root, name, maxSource)
	if errors.Is(err, fs.ErrNotExist) {
		return []HintEvent{}, nil
	}
	if err != nil {
		return nil, err
	}
	events := []HintEvent{}
	for line := range bytes.SplitSeq(b, []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var event HintEvent
		if json.Unmarshal(line, &event) != nil || event.HintID == "" {
			return nil, errors.New("invalid proof hint record")
		}
		events = append(events, event)
	}
	return events, nil
}

// ReadHints returns the append-only history, not just the current inbox.
func ReadHints(root *os.Root) ([]HintEvent, error) { return readHintLines(root, hintLog) }

// The writers are in separate processes. Check both sides of the open and
// issue each append with a single write; never truncate or follow a link.
func openHintLog(root *os.Root) (*os.File, error) {
	before, err := inspect(root, hintLog)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	flags := os.O_APPEND | os.O_CREATE | os.O_WRONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK
	f, err := root.OpenFile(hintLog, flags, 0600)
	if err != nil {
		return nil, err
	}
	if err := checkHintLog(root, f, before); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

func checkHintLog(root *os.Root, f *os.File, before os.FileInfo) error {
	st, err := f.Stat()
	if err != nil || !regular(st) || st.Mode().Perm() != 0600 {
		return errUnsafe
	}
	after, err := inspect(root, hintLog)
	if err != nil || !os.SameFile(st, after) || before != nil && !os.SameFile(before, st) {
		return errRotated
	}
	return nil
}

// AppendHint persists the event before its caller can commit an audit row.
func AppendHint(root *os.Root, event HintEvent) error {
	b, err := json.Marshal(event)
	if err != nil {
		return err
	}
	f, err := openHintLog(root)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := lockHintLog(f); err != nil {
		return err
	}
	line, err := hintLine(root, f, b)
	if err != nil {
		return err
	}
	if _, err := f.Write(line); err != nil {
		return err
	}
	return f.Sync()
}

// A worker must not be able to freeze guard observation by holding a lock.
func lockHintLog(f *os.File) error {
	for range 50 {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			return err
		}
		time.Sleep(2 * time.Millisecond)
	}
	return errors.New("busy hint log")
}

func hintLine(root *os.Root, f *os.File, b []byte) ([]byte, error) {
	st, err := f.Stat()
	if err != nil || !regular(st) {
		return nil, errUnsafe
	}
	line := append(b, '\n')
	if st.Size() > 0 {
		// Accept a final JSON record without an optional trailing newline.
		reader, err := openRegular(root, hintLog)
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		after, err := reader.Stat()
		if err != nil || !os.SameFile(st, after) {
			return nil, errRotated
		}
		var last [1]byte
		if _, err := reader.ReadAt(last[:], st.Size()-1); err != nil {
			return nil, err
		}
		if last[0] != '\n' {
			line = append([]byte{'\n'}, line...)
		}
	}
	if st.Size()+int64(len(line)) > maxSource {
		return nil, errUnsafe
	}
	return line, nil
}

type hintQueue struct {
	order  []string
	items  map[string]HintEvent
	status map[string]string
}

func foldHints(events []HintEvent) (hintQueue, error) {
	q := hintQueue{items: map[string]HintEvent{}, status: map[string]string{}}
	for _, e := range events {
		id := e.HintID
		if e.Status != "queued" && e.Status != "delivered" && e.Status != "acknowledged" {
			return q, errors.New("invalid proof hint status")
		}
		if q.status[id] == "" {
			q.order = append(q.order, id)
			q.items[id] = e
		}
		q.status[id] = e.Status
	}
	return q, nil
}

func (q hintQueue) next(acks []HintEvent, wave int) ([]HintEvent, []HintEvent) {
	consumed := map[string]HintEvent{}
	for _, ack := range acks {
		consumed[ack.HintID] = ack
	}
	inbox, changes := []HintEvent{}, []HintEvent{}
	for _, id := range q.order {
		if q.status[id] == "acknowledged" {
			continue
		}
		e := HintEvent{HintID: id, Wave: wave, Timestamp: time.Now().UTC().Format(time.RFC3339Nano)}
		if q.status[id] == "queued" {
			e.Status = "delivered"
			changes = append(changes, e)
		}
		if ack, ok := consumed[id]; ok {
			e.Status = "acknowledged"
			if ack.Wave > 0 {
				e.Wave = ack.Wave
			}
			changes = append(changes, e)
			continue
		}
		item := q.items[id]
		item.Status = "delivered"
		inbox = append(inbox, item)
	}
	return inbox, changes
}

func syncHintsAtBoundary(root *os.Root, wave int) error {
	events, err := ReadHints(root)
	if err != nil {
		return err
	}
	q, err := foldHints(events)
	if err != nil {
		return err
	}
	acks, err := readHintLines(root, hintACK)
	if err != nil {
		return err
	}
	inbox, changes := q.next(acks, wave)
	if err := replaceInbox(root, inbox); err != nil {
		return err
	}
	for _, event := range changes {
		if err := AppendHint(root, event); err != nil {
			return err
		}
	}
	return nil
}

func replaceInbox(root *os.Root, inbox []HintEvent) error {
	b, err := json.Marshal(inbox)
	if err != nil {
		return err
	}
	// A poll with no new hints must not continuously rotate the inbox.
	old, err := read(root, hintInbox, maxSource)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if bytes.Equal(old, b) {
		return nil
	}
	return write(root, hintInbox, b)
}
