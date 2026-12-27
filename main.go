package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintf(os.Stdout, "custom-syslog: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, output io.Writer) error {
	flags := flag.NewFlagSet("custom-syslog", flag.ContinueOnError)
	flags.SetOutput(output)
	address := flags.String("address", "127.0.0.1", "IP address to listen on")
	port := flags.Int("port", 514, "UDP syslog port (1-65535)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments: %v", flags.Args())
	}
	if *port < 1 || *port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}
	var lc net.ListenConfig
	conn, err := lc.ListenPacket(ctx, "udp", net.JoinHostPort(*address, strconv.Itoa(*port)))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer conn.Close()
	return serve(ctx, conn, output)
}

// serve preserves syslog headers and message contents, adding a newline only
// when needed. A single reader preserves datagram arrival order on stdout.
func serve(ctx context.Context, conn net.PacketConn, output io.Writer) error {
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	// Large enough for a full UDP datagram, plus an optional newline.
	buffer := make([]byte, 65536)
	for {
		n, _, err := conn.ReadFrom(buffer[:65535])
		if err != nil {
			if ctx.Err() != nil && errors.Is(err, net.ErrClosed) {
				return nil
			}
			return fmt.Errorf("receive: %w", err)
		}
		if n == 0 {
			continue
		}
		if buffer[n-1] != '\n' {
			buffer[n] = '\n'
			n++
		}
		written, err := output.Write(buffer[:n])
		if err != nil {
			return fmt.Errorf("write stdout: %w", err)
		}
		if written != n {
			return fmt.Errorf("write stdout: %w", io.ErrShortWrite)
		}
	}
}
