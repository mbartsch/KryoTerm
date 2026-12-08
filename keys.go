package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"strings"
)

func sshPositiveInteger(number *big.Int) []byte {
	data := number.Bytes()
	if len(data) > 0 && data[0]&0x80 != 0 {
		return append([]byte{0}, data...)
	}
	return data
}

func generateKey(algorithm, label string) (KeyEntry, []byte, error) {
	label = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(label))
	if label == "" {
		return KeyEntry{}, nil, fmt.Errorf("enter a key label")
	}
	result := KeyEntry{ID: NewRecordID(), Label: label, Kind: algorithm}
	var public, private []byte
	switch algorithm {
	case "Ed25519":
		key, secret, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return KeyEntry{}, nil, err
		}
		defer clear(secret)
		public = appendPuttySSHString(nil, []byte("ssh-ed25519"))
		public = appendPuttySSHString(public, key)
		private, err = marshalPuttyOpenSSH(public, "ssh-ed25519", [][]byte{key, secret}, label)
		if err != nil {
			return KeyEntry{}, nil, err
		}
		result.Public = "ssh-ed25519 "
	case "RSA":
		key, err := rsa.GenerateKey(rand.Reader, 3072)
		if err != nil {
			return KeyEntry{}, nil, err
		}
		public = appendPuttySSHString(nil, []byte("ssh-rsa"))
		public = appendPuttySSHString(public, sshPositiveInteger(big.NewInt(int64(key.E))))
		public = appendPuttySSHString(public, sshPositiveInteger(key.N))
		der := x509.MarshalPKCS1PrivateKey(key)
		defer clear(der)
		private = pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: der})
		result.Public = "ssh-rsa "
	default:
		return KeyEntry{}, nil, fmt.Errorf("choose Ed25519 or RSA")
	}
	result.Public += base64.StdEncoding.EncodeToString(public) + " " + label
	return result, private, nil
}

func (w *workspace) handleGenerateKey(response http.ResponseWriter, request *http.Request) {
	var choice struct {
		Label     string `json:"label"`
		Algorithm string `json:"algorithm"`
	}
	if err := decodeBody(response, request, &choice); err != nil || len(choice.Label) > 512 {
		http.Error(response, "Invalid key request", http.StatusBadRequest)
		return
	}
	data, err := w.generateKey(choice.Label, choice.Algorithm)
	if err != nil {
		writeServiceError(response, request, err, http.StatusBadRequest)
		return
	}
	respond(response, data)
}
