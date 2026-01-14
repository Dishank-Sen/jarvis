package main

import (
	"context"
	"my-personal-assistant/cli"
	"my-personal-assistant/utils/logger"
	"os"
	"os/signal"
	"syscall"

	"github.com/joho/godotenv"
)

func main(){
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	err := godotenv.Load()
	if err != nil {
		logger.Error("Error loading .env file")
		stop()
	}
	rootCmd := cli.Root(ctx)
	if err := rootCmd.Execute(); err != nil {
		logger.Error(err.Error())
		os.Exit(1)
	}
}