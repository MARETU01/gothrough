package main

import (
	"io"

	"github.com/MARETU01/gothrough/internal/config"
)

const startupBanner = `
   ____       _____ _                           _
  / ___| ___ |_   _| |__  _ __ ___  _   _  __ _| |__
 | |  _ / _ \  | | | '_ \| '__/ _ \| | | |/ _' | '_ \
 | |_| | (_) | | | | | | | | | (_) | |_| | (_| | | | |
  \____|\___/  |_| |_| |_|_|  \___/ \__,_|\__, |_| |_|
                                           |___/

`

func printStartupBanner(console io.Writer, settings config.LoggingSettings) {
	if settings.Format == "text" && (settings.Level == "info" || settings.Level == "debug") {
		_, _ = io.WriteString(console, startupBanner)
	}
}
