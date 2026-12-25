package transproxy

import (
	"io"
	"net"
	"testing"
	"time"
)

func TestProxyTimeoutDefaults(t *testing.T) {
	got, err := (ProxyTimeouts{}).withDefaults()
	if err != nil || got.ConnectTimeout != 10*time.Second || got.HeaderTimeout != 10*time.Second || got.IdleTimeout != 5*time.Minute {
		t.Fatalf("defaults = %+v, %v", got, err)
	}
	disabled, err := (ProxyTimeouts{IdleTimeout: -1}).withDefaults()
	if err != nil || disabled.IdleTimeout != -1 {
		t.Fatalf("disabled idle timeout = %+v, %v", disabled, err)
	}
	for _, input := range []ProxyTimeouts{{ConnectTimeout: -1}, {HeaderTimeout: -1}} {
		if _, err := input.withDefaults(); err == nil {
			t.Fatalf("accepted invalid timeouts: %+v", input)
		}
	}
}

func TestIdleTimeoutExpires(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	conn := withIdleTimeout(server, 60*time.Millisecond)
	_, err := conn.Read(make([]byte, 1))
	if e, ok := err.(net.Error); !ok || !e.Timeout() {
		t.Fatalf("idle read = %v; want timeout", err)
	}
}

func TestIdleTimeoutTracksActivityInEitherDirection(t *testing.T) {
	source, sourcePeer := net.Pipe()
	defer source.Close()
	defer sourcePeer.Close()
	dest, destPeer := net.Pipe()
	defer dest.Close()
	defer destPeer.Close()
	destPeer.SetDeadline(time.Now().Add(3 * time.Second))
	conn := withIdleTimeout(dest, 250*time.Millisecond, source)
	readDone := make(chan error, 1)
	go func() {
		_, err := source.Read(make([]byte, 1))
		readDone <- err
	}()
	for i := 0; i < 7; i++ {
		writeDone := make(chan error, 1)
		go func() { _, err := conn.Write([]byte("x")); writeDone <- err }()
		if _, err := io.ReadFull(destPeer, make([]byte, 1)); err != nil {
			t.Fatal(err)
		}
		if err := <-writeDone; err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-readDone:
			t.Fatalf("one-way activity did not keep both directions alive: %v", err)
		case <-time.After(50 * time.Millisecond):
		}
	}
	select {
	case err := <-readDone:
		if e, ok := err.(net.Error); !ok || !e.Timeout() {
			t.Fatalf("idle peer read = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("idle peer did not time out after traffic stopped")
	}
}

func TestActivityDoesNotExtendExplicitHeaderDeadline(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	conn := withIdleTimeout(server, time.Second)
	conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	readDone := make(chan error, 1)
	go func() { _, err := conn.Read(make([]byte, 1)); readDone <- err }()
	client.SetReadDeadline(time.Now().Add(time.Second))
	go func() {
		buf := make([]byte, 64)
		for {
			if _, err := client.Read(buf); err != nil {
				return
			}
		}
	}()
	for i := 0; i < 3; i++ {
		if _, err := conn.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	select {
	case err := <-readDone:
		if e, ok := err.(net.Error); !ok || !e.Timeout() {
			t.Fatalf("header read = %v", err)
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("activity extended the explicit header deadline")
	}
}

func TestIdleTimeoutCanBeDisabled(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	if got := withIdleTimeout(server, -1); got != server {
		t.Fatal("disabled idle timeout should leave the connection unchanged")
	}
}
