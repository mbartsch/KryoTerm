package main

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

func readTermiusLocalKey() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "secret-tool", "lookup", "service", "Termius", "account", "localKey")
	data, err := cmd.Output()
	if err != nil || len(data) == 0 || len(data) > 1024 {
		clear(data)
		return nil, fmt.Errorf("%w (Secret Service and secret-tool are required)", errTermiusKeyUnavailable)
	}
	return data, nil
}
