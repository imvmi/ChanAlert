// Package tdx 是通达信行情协议的一个最小客户端：K线（分钟、日线）、除权除息、证券列表，
// 以及扩展行情（期货、美股）。只取不复权的原始数据，复权在上层计算。
//
// 协议格式（报文头、压缩、K线和除权记录的字段布局）参考了公开的 pytdx 和 bensema/gotdx（MIT）。
package tdx

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// Client 是到一台行情服务器的连接。同一时刻只发一个请求；出错后连接即关闭，需要重新 Dial。
type Client struct {
	conn    net.Conn
	lead    byte // 请求报文首字节：主站 0x0c，扩展行情 0x01
	timeout time.Duration
	seq     uint32
	busy    chan struct{}
}

const (
	cmdHello = 0x000d
	cmdBars  = 0x0523
	cmdXDXR  = 0x000f
)

func dial(ctx context.Context, addr string, timeout time.Duration, lead byte) (*Client, error) {
	if timeout <= 0 {
		return nil, errors.New("超时必须大于 0")
	}
	conn, err := (&net.Dialer{Timeout: timeout}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	return &Client{conn: conn, lead: lead, timeout: timeout, busy: make(chan struct{}, 1)}, nil
}

// Dial 连接主站（A股、指数，端口 7709）并握手。
func Dial(ctx context.Context, addr string, timeout time.Duration) (*Client, error) {
	c, err := dial(ctx, addr, timeout, 0x0c)
	if err != nil {
		return nil, err
	}
	body, err := c.call(ctx, cmdHello, 1, []byte{1})
	if err == nil && len(body) < 189 {
		err = fmt.Errorf("握手响应过短：%d 字节", len(body))
	}
	if err != nil {
		c.Close()
		return nil, fmt.Errorf("通达信握手：%w", err)
	}
	return c, nil
}

func (c *Client) Close() error { return c.conn.Close() }

// call 发送一个请求并读回响应体（必要时解压）。
//
// 请求：首字节、4 字节序号、1 字节类型、2 × 2 字节长度（负载 + 2）、2 字节命令、负载。
// 响应：16 字节头（第 5 字节起为序号，第 10 字节起为命令，第 12、14 字节起为压缩前后长度），然后是响应体。
func (c *Client) call(ctx context.Context, cmd uint16, kind byte, payload []byte) (body []byte, err error) {
	select {
	case c.busy <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-c.busy }()
	deadline := time.Now().Add(c.timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	if err := c.conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { c.conn.SetDeadline(time.Now()) })
	defer func() {
		stop()
		if err == nil && ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil {
			c.conn.Close()
		}
	}()

	c.seq++
	req := make([]byte, 0, 12+len(payload))
	req = append(req, c.lead)
	req = binary.LittleEndian.AppendUint32(req, c.seq)
	req = append(req, kind)
	req = binary.LittleEndian.AppendUint16(req, uint16(len(payload)+2))
	req = binary.LittleEndian.AppendUint16(req, uint16(len(payload)+2))
	req = binary.LittleEndian.AppendUint16(req, cmd)
	req = append(req, payload...)
	if _, err := c.conn.Write(req); err != nil {
		return nil, err
	}

	var head [16]byte
	if _, err := io.ReadFull(c.conn, head[:]); err != nil {
		return nil, err
	}
	if seq, got := binary.LittleEndian.Uint32(head[5:]), binary.LittleEndian.Uint16(head[10:]); seq != c.seq || got != cmd {
		return nil, fmt.Errorf("响应不匹配：序号 %d 命令 %04x", seq, got)
	}
	zipped, size := int(binary.LittleEndian.Uint16(head[12:])), int(binary.LittleEndian.Uint16(head[14:]))
	body = make([]byte, zipped)
	if _, err := io.ReadFull(c.conn, body); err != nil {
		return nil, err
	}
	if zipped == size {
		return body, nil
	}
	zr, err := zlib.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	out, err := io.ReadAll(io.LimitReader(zr, int64(size)+1))
	if err != nil {
		return nil, err
	}
	if len(out) != size {
		return nil, fmt.Errorf("解压后长度 %d，应为 %d", len(out), size)
	}
	return out, nil
}
