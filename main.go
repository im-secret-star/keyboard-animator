package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"syscall"
	"time"
)

const brightnessPath = "/sys/class/leds/platform::kbd_backlight/brightness"

var pattern = []struct {
	value int
	wait  time.Duration
}{
	{1, 300 * time.Millisecond},
	{2, 600 * time.Millisecond},
	{1, 400 * time.Millisecond},
	{2, 900 * time.Millisecond},
	{1, 500 * time.Millisecond},
	{0, 6000 * time.Millisecond},
}

func writeSysfs(value int) error {
	f, err := os.OpenFile(brightnessPath, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(strconv.Itoa(value) + "\n")
	return err
}

func isPermErr(err error) bool {
	return errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EROFS)
}

func setBrightness(value int) error {
	if err := writeSysfs(value); err == nil {
		return nil
	} else if isPermErr(err) {
		return setViaLogind(value)
	} else {
		return err
	}
}

func main() {
	verbose := flag.Bool("v", false, "print every brightness value applied")
	flag.Parse()
	for {
		for _, step := range pattern {
			err := applyWithRetry(step.value)
			if err != nil {
				fmt.Fprintln(os.Stderr, "giving up:", err)
				os.Exit(1)
			}
			if *verbose {
				fmt.Printf("%d\n", step.value)
			}
			time.Sleep(step.wait)
		}
	}
}

func applyWithRetry(value int) error {
	backoff := 20 * time.Millisecond
	for {
		err := setBrightness(value)
		if err == nil {
			return nil
		}
		fmt.Fprintf(os.Stderr, "set %d failed: %v (retrying in %v)\n", value, err, backoff)
		time.Sleep(backoff)
		if backoff < time.Second {
			backoff *= 2
		}
	}
}
