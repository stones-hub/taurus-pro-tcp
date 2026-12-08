package tcp

import (
	"bytes"
	"log"
	"strings"
	"sync"
	"testing"
)

// syncBuffer 让 log 包的并发写入和测试里的读取互不竞争。
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// 消息体可能带密码、令牌等敏感数据，也可能很大：库自己的日志（读循环和默认 handler）
// 只能记录连接号、长度、错误，不能出现消息内容。覆盖正常消息、JSON 解析失败的帧和格式错误的数据。
func TestLogsNeverContainMessageContent(t *testing.T) {
	const secret = "S3cr3t-Token-do-not-log"

	out := &syncBuffer{}
	prev := log.Writer()
	log.SetOutput(out)
	t.Cleanup(func() { log.SetOutput(prev) })

	h := newRecordingHandler()
	h.inner = &defaultHandler{} // 默认 handler 也在检查范围内
	h.echo = true
	_, client := startPipeConnection(t, h)
	r := newFrameReader(client)

	msg := newSeqMessage(1)
	msg.Data = map[string]interface{}{"password": secret}
	frame, err := newTestProtocol().Pack(msg)
	if err != nil {
		t.Fatalf("pack: %v", err)
	}
	writeAll(t, client, concat(
		frame, // 正常消息
		rawFrame([]byte(`{"type":1,"password":"`+secret+`"`)), // 帧完整但 JSON 不合法
		[]byte("garbage "+secret+" garbage"),                  // 没有魔数的数据
		packFrame(t, 2),
	))
	expectEchoes(t, r, 1, 2)

	if logged := out.String(); strings.Contains(logged, secret) {
		t.Fatalf("library log contains message content:\n%s", logged)
	}
}
