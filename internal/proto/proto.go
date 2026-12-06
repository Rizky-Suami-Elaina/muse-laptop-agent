package proto

const Version = "0.2.2"

const (
	MsgHello = "hello"
	MsgFrame = "frame"
	MsgCmd   = "cmd"
	MsgAck   = "ack"
	MsgAgent = "agent"
)

const (
	ActionMouseMove   = "mouse/move"
	ActionMouseClick  = "mouse/click"
	ActionMouseScroll = "mouse/scroll"
	ActionKeyType     = "key/type"
	ActionKeyPress    = "key/press"
)

type Envelope struct {
	T         string `json:"t"`
	ID        int64  `json:"id,omitempty"`
	Role      string `json:"role,omitempty"`
	Version   string `json:"version,omitempty"`
	Data      string `json:"data,omitempty"`
	Action    string `json:"action,omitempty"`
	X         int    `json:"x,omitempty"`
	Y         int    `json:"y,omitempty"`
	Dx        int    `json:"dx,omitempty"`
	Dy        int    `json:"dy,omitempty"`
	Button    string `json:"button,omitempty"`
	Text      string `json:"text,omitempty"`
	Key       string `json:"key,omitempty"`
	OK        bool   `json:"ok,omitempty"`
	Error     string `json:"error,omitempty"`
	Connected bool   `json:"connected,omitempty"`
}
