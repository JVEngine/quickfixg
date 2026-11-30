package quickfix

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
)

// MessageStore persists sequence numbers and sent messages for resend.
type MessageStore interface {
	NextSenderSeqNum() int
	NextTargetSeqNum() int
	SetNextSenderSeqNum(int) error
	SetNextTargetSeqNum(int) error
	Save(seq int, msg []byte) error
	Get(begin, end int) [][]byte // end==0 means to latest
	Reset() error
	Close() error
}

// MemoryStore is an in-memory store.
type MemoryStore struct {
	mu     sync.Mutex
	sender int
	target int
	msgs   map[int][]byte
}

// NewMemoryStore creates a store with sequence numbers at 1.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{sender: 1, target: 1, msgs: map[int][]byte{}}
}

func (s *MemoryStore) NextSenderSeqNum() int { s.mu.Lock(); defer s.mu.Unlock(); return s.sender }
func (s *MemoryStore) NextTargetSeqNum() int { s.mu.Lock(); defer s.mu.Unlock(); return s.target }
func (s *MemoryStore) SetNextSenderSeqNum(n int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sender = n
	return nil
}
func (s *MemoryStore) SetNextTargetSeqNum(n int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.target = n
	return nil
}
func (s *MemoryStore) Save(seq int, msg []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.msgs[seq] = append([]byte(nil), msg...)
	return nil
}
func (s *MemoryStore) Get(begin, end int) [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if end == 0 || end >= s.sender {
		end = s.sender - 1
	}
	var out [][]byte
	for i := begin; i <= end; i++ {
		if m, ok := s.msgs[i]; ok {
			out = append(out, m)
		}
	}
	return out
}
func (s *MemoryStore) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sender, s.target, s.msgs = 1, 1, map[int][]byte{}
	return nil
}
func (s *MemoryStore) Close() error { return nil }

// FileStore is a MemoryStore backed by an append-only journal file.
// Journal lines: "S <n>", "T <n>", "M <seq> <raw with SOH as |>", "R".
type FileStore struct {
	*MemoryStore
	mu sync.Mutex
	f  *os.File
}

// NewFileStore opens (and replays) the journal at path.
func NewFileStore(path string) (*FileStore, error) {
	mem := NewMemoryStore()
	if f, err := os.Open(path); err == nil {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<24)
		for sc.Scan() {
			p := strings.SplitN(sc.Text(), " ", 3)
			switch p[0] {
			case "S", "T":
				if len(p) >= 2 {
					n, _ := strconv.Atoi(p[1])
					if p[0] == "S" {
						mem.sender = n
					} else {
						mem.target = n
					}
				}
			case "M":
				if len(p) == 3 {
					n, _ := strconv.Atoi(p[1])
					mem.msgs[n] = []byte(strings.ReplaceAll(p[2], "\x02", string(SOH)))
				}
			case "R":
				mem.sender, mem.target, mem.msgs = 1, 1, map[int][]byte{}
			}
		}
		f.Close()
		if err := sc.Err(); err != nil {
			return nil, err
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	return &FileStore{MemoryStore: mem, f: f}, nil
}

func (s *FileStore) write(format string, a ...any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := fmt.Fprintf(s.f, format, a...); err != nil {
		return err
	}
	return s.f.Sync()
}

func (s *FileStore) SetNextSenderSeqNum(n int) error {
	s.MemoryStore.SetNextSenderSeqNum(n)
	return s.write("S %d\n", n)
}
func (s *FileStore) SetNextTargetSeqNum(n int) error {
	s.MemoryStore.SetNextTargetSeqNum(n)
	return s.write("T %d\n", n)
}
func (s *FileStore) Save(seq int, msg []byte) error {
	s.MemoryStore.Save(seq, msg)
	return s.write("M %d %s\n", seq, strings.ReplaceAll(string(msg), string(SOH), "\x02"))
}
func (s *FileStore) Reset() error {
	s.MemoryStore.Reset()
	return s.write("R\n")
}
func (s *FileStore) Close() error { return s.f.Close() }
