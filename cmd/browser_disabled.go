//go:build !embedweb

package main

import "context"

func openBrowser(context.Context, string, string, int) {}
