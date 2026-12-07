package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/tmaxmax/go-sse"
)

func main() {
	r, err := http.NewRequest(http.MethodGet, "http://localhost:8000", http.NoBody)
	if err != nil {
		fmt.Fprintln(os.Stderr, "request error:", err)
		return
	}

	conn := sse.NewConnection(r)

	conn.SubscribeToAll(func(ev sse.Event) {
		fmt.Printf("event=%q data=%q\n", ev.Type, ev.Data)
	})

	fmt.Println("Connecting to http://localhost:8000...")
	if err := conn.Connect(); err != nil && !errors.Is(err, io.EOF) {
		fmt.Fprintln(os.Stderr, "connect error:", err)
	}
}
