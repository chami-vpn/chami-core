package tun

import (
	"context"
	stderrors "errors"
	"io"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/xtls/xray-core/common/buf"
	"github.com/xtls/xray-core/common/errors"
	"github.com/xtls/xray-core/common/net"
)

// A TUN destination needs its own dispatch even when an application reuses a local port.
type udpFlowKey struct {
	source net.Destination
	target net.Destination
}

const (
	maxUDPFlows          = 1024
	maxUDPFlowsPerSource = 64
	maxUDPQueuePerFlow   = 64
	maxQueuedUDPBytes    = 8 * 1024 * 1024
)

type udpConnectionHandler struct {
	sync.RWMutex

	udpConns           map[udpFlowKey]*udpConn
	flowsBySource      map[net.Destination]int
	queuedBytes        atomic.Int64
	activitySeq        atomic.Int64
	routeByDestination bool

	handleConnection func(conn net.Conn, dest net.Destination)
	writePacket      func(data []byte, src net.Destination, dst net.Destination) error
}

func newUdpConnectionHandler(handleConnection func(conn net.Conn, dest net.Destination), writePacket func(data []byte, src net.Destination, dst net.Destination) error) *udpConnectionHandler {
	handler := &udpConnectionHandler{
		udpConns:         make(map[udpFlowKey]*udpConn),
		flowsBySource:    make(map[net.Destination]int),
		handleConnection: handleConnection,
		writePacket:      writePacket,
	}

	return handler
}

func (u *udpConnectionHandler) evictLRULocked(onlySource *net.Destination, requireQueuedBytes bool) *udpConn {
	var victimKey udpFlowKey
	var victim *udpConn
	for key, c := range u.udpConns {
		if onlySource != nil && c.src != *onlySource {
			continue
		}
		if requireQueuedBytes && !c.queue.hasQueued() {
			continue
		}
		if victim == nil || c.lastActive.Load() < victim.lastActive.Load() {
			victimKey = key
			victim = c
		}
	}
	if victim == nil {
		return nil
	}
	delete(u.udpConns, victimKey)
	if u.flowsBySource[victim.src] <= 1 {
		delete(u.flowsBySource, victim.src)
	} else {
		u.flowsBySource[victim.src]--
	}
	victim.queue.discard()
	return victim
}

// HandlePacket handles UDP packets coming from tun, to forward to the dispatcher
// Each destination is dispatched separately so it is covered by its own routing decision.
func (u *udpConnectionHandler) HandlePacket(src net.Destination, dst net.Destination, data *buf.Buffer) {
	data.UDP = &dst
	key := u.flowKey(src, dst)

	u.RLock()
	conn, found := u.udpConns[key]
	if found {
		conn.lastActive.Store(u.activitySeq.Add(1))
		if !conn.queue.push(data) {
			errors.LogDebug(context.Background(), "drop udp with size ", data.Len(), " to ", dst.NetAddr(), " original ", conn.dst.NetAddr(), " > queue full")
			data.Release()
		}
		u.RUnlock()
		return
	}
	u.RUnlock()

	u.Lock()
	defer u.Unlock()
	if u.udpConns == nil {
		data.Release()
		return
	}

	conn, found = u.udpConns[key]
	if !found {
		limit := udpQueueLimit
		if u.routeByDestination {
			limit = maxUDPQueuePerFlow
		}
		queue := newPacketQueue(limit)
		if u.routeByDestination {
			queue.totalBytes = &u.queuedBytes
			if !queue.push(data) {
				// Global byte budget is full; evict LRU flows that actually hold queued bytes
				// (preferring flows from the same source, then global) so stalled flows cannot
				// starve DNS or new UDP traffic below the flow-count cap.
				pushed := false
				for range 8 {
					victim := u.evictLRULocked(&src, true)
					if victim == nil {
						victim = u.evictLRULocked(nil, true)
					}
					if victim == nil {
						break
					}
					if queue.push(data) {
						pushed = true
						break
					}
				}
				if !pushed {
					errors.LogDebug(context.Background(), "drop udp with size ", data.Len(), " to ", dst.NetAddr(), " > queue full 2")
					data.Release()
					return
				}
			}
			if u.flowsBySource[src] >= maxUDPFlowsPerSource {
				u.evictLRULocked(&src, false)
			} else if len(u.udpConns) >= maxUDPFlows {
				u.evictLRULocked(nil, false)
			}
			u.flowsBySource[src]++
		} else if !queue.push(data) {
			errors.LogDebug(context.Background(), "drop udp with size ", data.Len(), " to ", dst.NetAddr(), " > queue full 2")
			data.Release()
			return
		}
		conn = &udpConn{handler: u, queue: queue, src: src, dst: dst}
		conn.lastActive.Store(u.activitySeq.Add(1))
		u.udpConns[key] = conn

		go u.handleConnection(conn, dst)
		return
	}

	conn.lastActive.Store(u.activitySeq.Add(1))
	// queue the packet for the reader of the connection, or discard it
	if !conn.queue.push(data) {
		errors.LogDebug(context.Background(), "drop udp with size ", data.Len(), " to ", dst.NetAddr(), " original ", conn.dst.NetAddr(), " > queue full 2")
		data.Release()
	}
}

func (u *udpConnectionHandler) flowKey(src, dst net.Destination) udpFlowKey {
	if !u.routeByDestination {
		dst = net.Destination{}
	}
	return udpFlowKey{src, dst}
}

func (u *udpConnectionHandler) connectionFinished(conn *udpConn) {
	u.Lock()
	defer u.Unlock()
	key := u.flowKey(conn.src, conn.dst)
	if u.udpConns[key] == conn {
		delete(u.udpConns, key)
		if u.routeByDestination {
			if u.flowsBySource[conn.src] <= 1 {
				delete(u.flowsBySource, conn.src)
			} else {
				u.flowsBySource[conn.src]--
			}
		}
		conn.queue.discard()
	}
}

// close releases queued packets, wakes pending readers and prevents new flows.
func (u *udpConnectionHandler) close() {
	u.Lock()
	defer u.Unlock()
	for _, conn := range u.udpConns {
		conn.queue.discard()
	}
	u.udpConns = nil
	u.flowsBySource = nil
}

// udp connection abstraction
type udpConn struct {
	handler *udpConnectionHandler

	queue      *packetQueue
	src        net.Destination
	dst        net.Destination
	lastActive atomic.Int64
}

func (c *udpConn) ReadMultiBuffer() (buf.MultiBuffer, error) {
	b, ok := c.queue.pop()
	if !ok {
		return nil, io.EOF
	}
	return buf.MultiBuffer{b}, nil
}

// Read packets from the connection
func (c *udpConn) Read(p []byte) (int, error) {
	b, ok := c.queue.pop()
	if !ok {
		return 0, io.EOF
	}
	defer b.Release()
	n := copy(p, b.Bytes())
	if n != int(b.Len()) {
		return 0, io.ErrShortBuffer
	}
	return n, nil
}

func (c *udpConn) WriteMultiBuffer(mb buf.MultiBuffer) error {
	c.lastActive.Store(c.handler.activitySeq.Add(1))
	for i, b := range mb {
		dst := c.dst
		if b.UDP != nil {
			if b.UDP.Address.Family().IsDomain() {
				errors.LogError(context.Background(), "impossible domain packet ", b.UDP, " reply via original target ", dst)
			} else {
				dst = *b.UDP
			}
		}
		err := c.handler.writePacket(b.Bytes(), dst, c.src)
		if err != nil {
			if stderrors.Is(err, syscall.EAGAIN) || stderrors.Is(err, syscall.ENOBUFS) {
				b.Release()
				continue
			}
			buf.ReleaseMulti(mb[i:])
			return err
		}
		b.Release()
	}
	return nil
}

// Write returning packets back
func (c *udpConn) Write(p []byte) (int, error) {
	c.lastActive.Store(c.handler.activitySeq.Add(1))
	// sending packets back mean sending payload with source/destination reversed
	err := c.handler.writePacket(p, c.dst, c.src)
	if err != nil {
		if stderrors.Is(err, syscall.EAGAIN) || stderrors.Is(err, syscall.ENOBUFS) {
			return len(p), nil
		}
		return 0, err
	}

	return len(p), nil
}

func (c *udpConn) Close() error {
	c.handler.connectionFinished(c)

	return nil
}

func (c *udpConn) LocalAddr() net.Addr {
	return c.dst.RawNetAddr()
}

func (c *udpConn) RemoteAddr() net.Addr {
	return c.src.RawNetAddr()
}

func (c *udpConn) SetDeadline(t time.Time) error {
	return nil
}

func (c *udpConn) SetReadDeadline(t time.Time) error {
	return nil
}

func (c *udpConn) SetWriteDeadline(t time.Time) error {
	return nil
}

// udpQueueLimit bounds the packets waiting for one UDP flow; more are dropped.
const udpQueueLimit = 1024

// packetQueue holds the packets waiting for one UDP flow. Unlike a buffered
// channel of the same bound it only allocates for packets actually queued, so
// the many idle flows kept until the idle timeout cost next to nothing.
type packetQueue struct {
	mu          sync.Mutex
	items       []*buf.Buffer
	limit       int
	notify      chan struct{}
	closed      bool
	totalBytes  *atomic.Int64
	queuedCount atomic.Int32
}

func (q *packetQueue) hasQueued() bool {
	return q.queuedCount.Load() > 0
}

func newPacketQueue(limit int) *packetQueue {
	return &packetQueue{limit: limit, notify: make(chan struct{}, 1)}
}

// push queues b and reports whether it was accepted.
func (q *packetQueue) push(b *buf.Buffer) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed || len(q.items) >= q.limit {
		return false
	}
	if q.totalBytes != nil {
		charge := int64(max(b.Len(), buf.Size))
		if q.totalBytes.Add(charge) > maxQueuedUDPBytes {
			q.totalBytes.Add(-charge)
			return false
		}
	}
	q.items = append(q.items, b)
	q.queuedCount.Store(int32(len(q.items)))
	select {
	case q.notify <- struct{}{}:
	default:
	}
	return true
}

// pop blocks until a packet is queued or the queue is closed and drained.
func (q *packetQueue) pop() (*buf.Buffer, bool) {
	for {
		q.mu.Lock()
		if len(q.items) > 0 {
			b := q.items[0]
			if q.totalBytes != nil {
				q.totalBytes.Add(-int64(max(b.Len(), buf.Size)))
			}
			q.items[0] = nil
			q.items = q.items[1:]
			if len(q.items) == 0 {
				q.items = nil
			}
			q.queuedCount.Store(int32(len(q.items)))
			q.mu.Unlock()
			return b, true
		}
		if q.closed {
			q.mu.Unlock()
			return nil, false
		}
		q.mu.Unlock()
		<-q.notify
	}
}

// A removed TUN flow no longer has a consumer. Release its pending packets.
func (q *packetQueue) discard() {
	q.close()
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, b := range q.items {
		if q.totalBytes != nil {
			q.totalBytes.Add(-int64(max(b.Len(), buf.Size)))
		}
		b.Release()
	}
	q.items = nil
	q.queuedCount.Store(0)
}

func (q *packetQueue) close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.closed {
		q.closed = true
		close(q.notify)
	}
}
