//go:build darwin && cgo

package main

func readTermiusLocalKey() ([]byte, error) {
	key, err := readKeychainPassword("Termius", "localKey", 1024)
	if err != nil || len(key) == 0 {
		return nil, errTermiusKeyUnavailable
	}
	return key, nil
}
