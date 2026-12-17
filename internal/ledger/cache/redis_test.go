package cache

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeRESPServer отвечает на HELLO и служебные команды go-redis, а на PING
// отвечает +PONG. Любую следующую команду он принимает и не отвечает:
// так имитируется зависший Redis без внешних зависимостей.
func startHangingRedis(t *testing.T) (addr string, stop func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	done := make(chan struct{})
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serveHangingConn(conn, done)
		}
	}()
	return listener.Addr().String(), func() {
		close(done)
		_ = listener.Close()
	}
}

func serveHangingConn(conn net.Conn, done <-chan struct{}) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	writer := bufio.NewWriter(conn)
	for {
		args, err := readRESPCommand(reader)
		if err != nil {
			return
		}
		command := strings.ToUpper(args[0])
		switch command {
		case "HELLO":
			// Заставляем go-redis перейти на RESP2 и продолжить инициализацию.
			_, _ = writer.WriteString("-ERR unknown command 'HELLO'\r\n")
		case "CLIENT":
			_, _ = writer.WriteString("+OK\r\n")
		case "PING":
			_, _ = writer.WriteString("+PONG\r\n")
		default:
			// Зависаем: клиент должен прервать операцию по таймауту.
			<-done
			return
		}
		if err := writer.Flush(); err != nil {
			return
		}
	}
}

func readRESPCommand(reader *bufio.Reader) ([]string, error) {
	line, err := reader.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if !strings.HasPrefix(line, "*") {
		return strings.Fields(line), nil
	}
	count, err := strconv.Atoi(strings.TrimPrefix(line, "*"))
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, count)
	for i := 0; i < count; i++ {
		header, err := reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		header = strings.TrimSuffix(strings.TrimSuffix(header, "\n"), "\r")
		if !strings.HasPrefix(header, "$") {
			return nil, fmt.Errorf("unexpected RESP header %q", header)
		}
		size, err := strconv.Atoi(strings.TrimPrefix(header, "$"))
		if err != nil {
			return nil, err
		}
		data := make([]byte, size+2)
		if _, err := io.ReadFull(reader, data); err != nil {
			return nil, err
		}
		args = append(args, string(data[:size]))
	}
	return args, nil
}

// closedAddress возвращает локальный адрес, на котором заведомо никто не слушает.
func closedAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	return address
}

func TestNewUnavailableRedisFailsFast(t *testing.T) {
	started := time.Now()
	client, err := New(context.Background(), closedAddress(t), 0, "", 150*time.Millisecond)
	if err == nil {
		_ = client.Close()
		t.Fatal("expected error for unavailable Redis")
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Errorf("connection attempt took too long: %v", elapsed)
	}
}

func TestClientOptionsUseShortTimeoutsAndNoRetries(t *testing.T) {
	address, stop := startHangingRedis(t)
	defer stop()

	timeout := 150 * time.Millisecond
	client, err := New(context.Background(), address, 0, "", timeout)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer func() { _ = client.Close() }()

	options := client.client.Options()
	if options.DialTimeout != timeout || options.ReadTimeout != timeout || options.WriteTimeout != timeout {
		t.Errorf("expected all Redis timeouts %v, got dial=%v read=%v write=%v",
			timeout, options.DialTimeout, options.ReadTimeout, options.WriteTimeout)
	}
	if options.PoolTimeout != timeout {
		t.Errorf("expected pool timeout %v, got %v", timeout, options.PoolTimeout)
	}
	// go-redis нормализует -1 (disabled) в MaxRetries=0: повторов нет.
	if options.MaxRetries != 0 {
		t.Errorf("expected retries disabled (MaxRetries=0), got %d", options.MaxRetries)
	}
	if !options.ContextTimeoutEnabled {
		t.Error("expected ContextTimeoutEnabled=true")
	}
	if DefaultTimeout < 100*time.Millisecond || DefaultTimeout > 300*time.Millisecond {
		t.Errorf("DefaultTimeout must be 100-300ms, got %v", DefaultTimeout)
	}
}

func TestHangingRedisOperationsTimeOut(t *testing.T) {
	address, stop := startHangingRedis(t)
	defer stop()

	client, err := New(context.Background(), address, 0, "", 150*time.Millisecond)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer func() { _ = client.Close() }()

	operations := []struct {
		name string
		call func(context.Context) error
	}{
		{name: "get", call: func(ctx context.Context) error {
			var value string
			return client.Get(ctx, "key", &value)
		}},
		{name: "set", call: func(ctx context.Context) error {
			return client.Set(ctx, "key", "value", time.Minute)
		}},
		{name: "get int", call: func(ctx context.Context) error {
			_, err := client.GetInt(ctx, "version")
			return err
		}},
		{name: "incr", call: func(ctx context.Context) error {
			_, err := client.Incr(ctx, "version")
			return err
		}},
		{name: "delete", call: func(ctx context.Context) error {
			return client.Delete(ctx, "key")
		}},
	}

	for _, operation := range operations {
		t.Run(operation.name, func(t *testing.T) {
			started := time.Now()
			err := operation.call(context.Background())
			elapsed := time.Since(started)
			if err == nil {
				t.Fatal("expected timeout error from hanging Redis")
			}
			if elapsed < 50*time.Millisecond || elapsed > time.Second {
				t.Errorf("operation must stop after ~150ms, took %v (err=%v)", elapsed, err)
			}
		})
	}
}
