// Fixture-only HTTP relay to the nested daemon's private Unix socket.
package main

import (
	"bufio"
	"fmt"
	"net"
	"net/http"
	"os"
	"time"
)

func main() {
	socket, err := net.DialTimeout("unix", "/arena/daemon.sock", 5*time.Second)
	if err != nil {
		fmt.Fprintln(os.Stderr, "isolated Docker socket unavailable")
		os.Exit(1)
	}
	defer socket.Close()
	_ = socket.SetDeadline(time.Now().Add(50 * time.Second))
	req, err := http.ReadRequest(bufio.NewReader(os.Stdin))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if req.Host != "isolated-docker.invalid" {
		fmt.Fprintln(os.Stderr, "fixture host mismatch")
		os.Exit(1)
	}
	if err = req.Write(socket); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	resp, err := http.ReadResponse(bufio.NewReader(socket), req)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	if err = resp.Write(os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
