package main

import (
	"fmt"
)

func main() {
	body := &msgBuf{}
	body.strWire("leds")
	body.strWire("platform::kbd_backlight")
	body.u32(1)
	fmt.Printf("body len: %d, expect 44\n", len(body.buf))
	msg := buildMessage(2, "org.freedesktop.login1",
		"/org/freedesktop/login1/session/auto",
		"org.freedesktop.login1.Session", "SetBrightness", "ssu", body.buf)
	fmt.Printf("SetBrightness message (%d bytes):\n", len(msg))
	for i := 0; i < len(msg); i += 16 {
		fmt.Printf("%02x: ", i)
		for j := 0; j < 16 && i+j < len(msg); j++ {
			fmt.Printf("%02x ", msg[i+j])
		}
		fmt.Println()
	}

	c, err := dialBus()
	if err != nil {
		fmt.Printf("dialBus FAIL: %v\n", err)
		return
	}
	defer c.close()
	fmt.Println("dialBus OK")
	if _, err := c.call("org.freedesktop.login1",
		"/org/freedesktop/login1/session/auto",
		"org.freedesktop.login1.Session", "SetBrightness", "ssu", body.buf); err != nil {
		fmt.Printf("SetBrightness FAIL: %v\n", err)
		return
	}
	fmt.Println("SetBrightness OK")
}
