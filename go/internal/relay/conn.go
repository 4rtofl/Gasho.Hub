package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"strconv"
	"sync"

	"github.com/coder/websocket"
)

// conn is one connection: a working server's gasho-daemon or a browser.
type conn struct {
	ws     *websocket.Conn
	daemon bool
	// machine is the working server's id once it said hello; device is the browser's.
	machine string
	device  string

	mu      sync.Mutex
	queue   []out
	stopped bool
	wake    chan struct{}
}

// out is a message to send, or the close to send (code set).
type out struct {
	text   []byte
	code   websocket.StatusCode
	reason string
}

func (c *conn) push(o out) {
	c.mu.Lock()
	if c.stopped {
		c.mu.Unlock()
		return
	}
	c.queue = append(c.queue, o)
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// send queues a text message.
func (c *conn) send(msg []byte) { c.push(out{text: msg}) }

// close queues a close with its code; nothing is sent after it.
func (c *conn) close(code websocket.StatusCode, reason string) {
	c.push(out{code: code, reason: reason})
}

// stop ends the writer once what is queued is sent.
func (c *conn) stop() {
	c.mu.Lock()
	c.stopped = true
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// write sends what is queued, in order, until stop or a close.
func (c *conn) write(ctx context.Context) {
	for {
		c.mu.Lock()
		batch, stopped := c.queue, c.stopped
		c.queue = nil
		c.mu.Unlock()
		for _, o := range batch {
			if o.code != 0 {
				c.mu.Lock()
				c.stopped = true
				c.mu.Unlock()
				_ = c.ws.Close(o.code, o.reason)
				return
			}
			if err := c.ws.Write(ctx, websocket.MessageText, o.text); err != nil {
				return
			}
		}
		if stopped {
			return
		}
		select {
		case <-c.wake:
		case <-ctx.Done():
			return
		}
	}
}

// object writes a JSON object from its keys and values, in that order: a json.RawMessage or []byte as it is, a string
// or a number as JSON, anything else through encoding/json. It is cheaper than a map for the large pages relayed.
func object(pairs ...any) []byte {
	var b bytes.Buffer
	b.WriteByte('{')
	for i := 0; i+1 < len(pairs); i += 2 {
		if i > 0 {
			b.WriteByte(',')
		}
		key, _ := json.Marshal(pairs[i])
		b.Write(key)
		b.WriteByte(':')
		switch v := pairs[i+1].(type) {
		case json.RawMessage:
			b.Write(v)
		case string:
			s, _ := json.Marshal(v)
			b.Write(s)
		case int:
			b.WriteString(strconv.Itoa(v))
		case int64:
			b.WriteString(strconv.FormatInt(v, 10))
		default:
			s, err := json.Marshal(v)
			if err != nil {
				s = []byte("null")
			}
			b.Write(s)
		}
	}
	b.WriteByte('}')
	return b.Bytes()
}
