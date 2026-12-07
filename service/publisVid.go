package service

import (
	"fmt"
	"time"
	
	"github.com/tmaxmax/go-sse"
)

func PublisMsg(server *sse.Server) {
	msg := &sse.Message{}

	msg.AppendData("halloWorld")
	
	ticker := time.NewTicker(time.Second)
	
	defer ticker.Stop()

	for range ticker.C {
		// _ = server.Publish(msg)
		if err := server.Publish(msg); err != nil {
			fmt.Println("publish error:", err)
		}	
	}
}
