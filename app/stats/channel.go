package stats

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/common/errors"
)

// Channel is an implementation of stats.Channel.
type ChannelImpl struct {
	channel     chan channelMessage
	subscribers []chan interface{}

	// Synchronization components
	access sync.RWMutex
	closed chan struct{}

	// Channel options
	blocking   bool // Set blocking state if channel buffer reaches limit
	bufferSize int  // Set to 0 as no buffering
	subsLimit  int  // Set to 0 as no subscriber limit
}

// NewChannel creates an instance of Statistics Channel.
func NewChannel(config *ChannelConfig) *ChannelImpl {
	return &ChannelImpl{
		channel:    make(chan channelMessage, config.BufferSize),
		subsLimit:  int(config.SubscriberLimit),
		bufferSize: int(config.BufferSize),
		blocking:   config.Blocking,
	}
}

// Subscribers implements stats.Channel.
func (c *ChannelImpl) Subscribers() []chan interface{} {
	c.access.RLock()
	defer c.access.RUnlock()
	return c.subscribers
}

// Subscribe implements stats.Channel.
func (c *ChannelImpl) Subscribe() (chan interface{}, error) {
	c.access.Lock()
	defer c.access.Unlock()
	if c.subsLimit > 0 && len(c.subscribers) >= c.subsLimit {
		return nil, errors.New("Number of subscribers has reached limit")
	}
	subscriber := make(chan interface{}, c.bufferSize)
	c.subscribers = append(c.subscribers, subscriber)
	return subscriber, nil
}

// Unsubscribe implements stats.Channel.
func (c *ChannelImpl) Unsubscribe(subscriber chan interface{}) error {
	c.access.Lock()
	defer c.access.Unlock()
	for i, s := range c.subscribers {
		if s == subscriber {
			// Copy to new memory block to prevent modifying original data
			subscribers := make([]chan interface{}, len(c.subscribers)-1)
			copy(subscribers[:i], c.subscribers[:i])
			copy(subscribers[i:], c.subscribers[i+1:])
			c.subscribers = subscribers
		}
	}
	return nil
}

// Publish implements stats.Channel.
func (c *ChannelImpl) Publish(ctx context.Context, msg interface{}) {
	c.publish(channelMessage{context: ctx, message: msg})
}

// PublishWithTimeout lets delivery outlive the caller. Publish returning
// only guarantees that the message was handed off, not that it was read.
func PublishWithTimeout(c Channel, msg any, timeout time.Duration) {
	pub := newTimedMessage(msg, timeout)
	if impl, ok := c.(*ChannelImpl); ok {
		impl.publish(pub)
		return
	}
	// Third-party channels have no completion signal. Keep the deadline
	// in force for asynchronous delivery, as required by the Channel API.
	c.Publish(pub.context, msg)
}

func newTimedMessage(msg any, timeout time.Duration) channelMessage {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	return channelMessage{context: ctx, message: msg, finish: cancel}
}

func (c *ChannelImpl) publish(pub channelMessage) {
	select {
	case <-c.closed:
		if pub.finish != nil {
			pub.finish()
		}
	default:
		if c.blocking {
			pub.publish(c.channel)
		} else {
			pub.publishNonBlocking(c.channel)
		}
	}
}

// Running returns whether the channel is running.
func (c *ChannelImpl) Running() bool {
	select {
	case <-c.closed: // Channel closed
	default: // Channel running or not initialized
		if c.closed != nil { // Channel initialized
			return true
		}
	}
	return false
}

// Start implements common.Runnable.
func (c *ChannelImpl) Start() error {
	c.access.Lock()
	defer c.access.Unlock()
	if !c.Running() {
		c.closed = make(chan struct{}) // Reset close signal
		go func() {
			for {
				select {
				case pub := <-c.channel: // Published message received
					pub.deliver(c.Subscribers(), c.blocking)
				case <-c.closed: // Channel closed
					for _, sub := range c.Subscribers() { // Remove all subscribers
						common.Must(c.Unsubscribe(sub))
						close(sub)
					}
					return
				}
			}
		}()
	}
	return nil
}

// Close implements common.Closable.
func (c *ChannelImpl) Close() error {
	c.access.Lock()
	defer c.access.Unlock()
	if c.Running() {
		close(c.closed) // Send closed signal
	}
	return nil
}

// channelMessage is the published message with guaranteed delivery.
// message is discarded only when the context is early cancelled.
type channelMessage struct {
	context context.Context
	message interface{}
	finish  func() // only for messages that own their timeout
}

func (c channelMessage) publish(publisher chan channelMessage) {
	select {
	case publisher <- c:
	case <-c.context.Done():
	}
}

func (c channelMessage) publishNonBlocking(publisher chan channelMessage) {
	select {
	case publisher <- c:
	default: // Create another goroutine to keep sending message
		go c.publish(publisher)
	}
}

func (c channelMessage) deliver(subscribers []chan interface{}, blocking bool) {
	// Only a timed publication needs to track the last asynchronous send.
	if c.finish != nil {
		if blocking || len(subscribers) == 0 {
			defer c.finish()
			c.finish = nil
		} else if len(subscribers) > 1 {
			var left atomic.Int64
			left.Store(int64(len(subscribers)))
			cancel := c.finish
			c.finish = func() {
				if left.Add(-1) == 0 {
					cancel()
				}
			}
		}
	}
	for _, sub := range subscribers {
		if !blocking {
			select {
			case sub <- c.message:
				if c.finish != nil {
					c.finish()
				}
			default:
				go c.broadcast(sub)
			}
		} else {
			c.broadcast(sub)
		}
	}
}

func (c channelMessage) broadcast(subscriber chan interface{}) {
	select {
	case subscriber <- c.message:
	case <-c.context.Done():
	}
	if c.finish != nil {
		c.finish()
	}
}
