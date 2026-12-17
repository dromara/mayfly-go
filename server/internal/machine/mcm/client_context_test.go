package mcm

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

func TestRunWithContextCancellationAndTimeout(t *testing.T) {
	addr := startExecSSHServer(t, func(channel ssh.Channel, _ string) {
		_ = channel
		time.Sleep(30 * time.Second)
	})
	client := newExecTestClient(t, addr)

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	started := time.Now()
	_, err := client.RunWithContext(ctx, 5*time.Second, "sleep 30")
	require.ErrorIs(t, err, context.Canceled)
	require.Less(t, time.Since(started), 2*time.Second)

	client = newExecTestClient(t, addr)
	started = time.Now()
	_, err = client.RunWithContext(context.Background(), 100*time.Millisecond, "sleep 30")
	require.ErrorIs(t, err, ErrRunTimeout)
	require.Less(t, time.Since(started), 2*time.Second)
}

func TestRunWithContextSuccess(t *testing.T) {
	addr := startExecSSHServer(t, func(channel ssh.Channel, command string) {
		_, _ = io.WriteString(channel, "ok:"+command)
		_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{Status: 0}))
		_ = channel.Close()
	})
	client := newExecTestClient(t, addr)
	output, err := client.RunWithContext(context.Background(), time.Second, "echo ok")
	require.NoError(t, err)
	require.Equal(t, "ok:echo ok", output)
}

func newExecTestClient(t *testing.T, addr string) *Cli {
	t.Helper()
	sshClient, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "exec-test", HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	require.NoError(t, err)
	conn := &sshConn{client: sshClient}
	t.Cleanup(func() { _ = conn.Close() })
	return &Cli{sshConn: conn, Info: new(MachineInfo)}
}

func startExecSSHServer(t *testing.T, handle func(ssh.Channel, string)) string {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(key)
	require.NoError(t, err)
	config := &ssh.ServerConfig{NoClientAuth: true}
	config.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go serveExecSSHConn(conn, config, handle)
		}
	}()
	return listener.Addr().String()
}

func serveExecSSHConn(conn net.Conn, config *ssh.ServerConfig, handle func(ssh.Channel, string)) {
	defer func() { _ = conn.Close() }()
	sshConn, channels, requests, err := ssh.NewServerConn(conn, config)
	if err != nil {
		return
	}
	defer func() { _ = sshConn.Close() }()
	go ssh.DiscardRequests(requests)
	for newChannel := range channels {
		if newChannel.ChannelType() != "session" {
			_ = newChannel.Reject(ssh.UnknownChannelType, "only session is supported")
			continue
		}
		channel, channelRequests, err := newChannel.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer func() { _ = channel.Close() }()
			for request := range channelRequests {
				if request.Type != "exec" {
					_ = request.Reply(false, nil)
					continue
				}
				var payload struct{ Command string }
				if err := ssh.Unmarshal(request.Payload, &payload); err != nil {
					_ = request.Reply(false, nil)
					return
				}
				if err := request.Reply(true, nil); err != nil {
					return
				}
				handle(channel, payload.Command)
				return
			}
		}()
	}
}
