//go:build !darwin && !windows && !linux

package gateway

import (
	"crypto/x509"
	"errors"
)

var errTrustHere = errors.New("magpie can't add a CA to this system's trusted certificates: add the local CA's file to them by hand")

func canAskTrust() bool                         { return true }
func trustCommand(string) string                { return "" }
func untrustCommand() string                    { return "" }
func osTrust(string, *x509.Certificate) error   { return errTrustHere }
func osUntrust(string, *x509.Certificate) error { return errTrustHere }
func osVerifies(leaf, _ *x509.Certificate) bool { return platformVerifies(leaf) }
