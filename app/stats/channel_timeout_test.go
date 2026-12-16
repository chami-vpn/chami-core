package stats

import (
	"context"
	"testing"
	"time"
)

func TestTimedDelivery(t *testing.T) {
	for _, blocking := range []bool{true, false} {
		name := "async"
		if blocking {
			name = "blocking"
		}
		t.Run(name, func(t *testing.T) {
			c := NewChannel(&ChannelConfig{Blocking: blocking})
			if err := c.Start(); err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			a, _ := c.Subscribe()
			b, _ := c.Subscribe()
			pub := newTimedMessage("result", 4*time.Second)
			defer pub.finish()
			c.publish(pub)
			for _, sub := range []chan any{a, b} {
				if err := pub.context.Err(); err != nil {
					t.Fatalf("canceled before last subscriber: %v", err)
				}
				select {
				case msg := <-sub:
					if msg != "result" {
						t.Fatalf("unexpected message %v", msg)
					}
				case <-time.After(time.Second):
					t.Fatal("missing publication")
				}
			}
			select {
			case <-pub.context.Done():
				if pub.context.Err() != context.Canceled {
					t.Fatal(pub.context.Err())
				}
			case <-time.After(time.Second):
				t.Fatal("timer still active after delivery")
			}
		})
	}
}

func TestTimedDeliveryWithoutSubscribers(t *testing.T) {
	pub := newTimedMessage(1, time.Minute)
	defer pub.finish()
	pub.deliver(nil, false)
	if pub.context.Err() != context.Canceled {
		t.Fatal("unused timer still active")
	}
}

func TestTimedDeliveryDeadline(t *testing.T) {
	pub := newTimedMessage(1, 10*time.Millisecond)
	defer pub.finish()
	pub.deliver([]chan any{make(chan any)}, true)
	if pub.context.Err() != context.DeadlineExceeded {
		t.Fatalf("blocked delivery: %v", pub.context.Err())
	}
}

func TestTimedDeliveryClosed(t *testing.T) {
	c := NewChannel(&ChannelConfig{})
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	pub := newTimedMessage(1, time.Minute)
	defer pub.finish()
	c.publish(pub)
	if pub.context.Err() != context.Canceled {
		t.Fatal("closed channel retained the publication timer")
	}
}
