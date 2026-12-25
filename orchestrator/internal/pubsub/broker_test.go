package pubsub

import (
	"sync"
	"testing"
)

func TestBrokerFanOutAndUnsubscribe(t *testing.T) {
	var b Broker[string]
	id1, ch1 := b.Subscribe(4)
	id2, ch2 := b.Subscribe(4)

	b.Publish("first")
	b.Publish("second")

	for name, ch := range map[string]<-chan string{"sub1": ch1, "sub2": ch2} {
		if got := <-ch; got != "first" {
			t.Fatalf("%s first = %q, want first", name, got)
		}
		if got := <-ch; got != "second" {
			t.Fatalf("%s second = %q, want second", name, got)
		}
	}

	b.Unsubscribe(id1)
	b.Unsubscribe(id1) // idempotent
	if _, ok := <-ch1; ok {
		t.Fatal("expected ch1 to be closed after Unsubscribe")
	}

	b.Publish("third")
	if got := <-ch2; got != "third" {
		t.Fatalf("sub2 third = %q, want third", got)
	}
	b.Unsubscribe(id2)
}

func TestBrokerDropsWhenBufferFull(t *testing.T) {
	var b Broker[int]
	id, ch := b.Subscribe(1)
	defer b.Unsubscribe(id)

	b.Publish(1)
	b.Publish(2)
	b.Publish(3)

	if got := <-ch; got != 1 {
		t.Fatalf("got %d, want first event 1", got)
	}
}

func TestBrokerConcurrentPublishAndUnsubscribe(t *testing.T) {
	var b Broker[int]
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				b.Publish(n*1000 + j)
			}
		}(i)
	}
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				id, ch := b.Subscribe(2)
				b.Unsubscribe(id)
				for range ch {
				}
			}
		}()
	}
	wg.Wait()
}
