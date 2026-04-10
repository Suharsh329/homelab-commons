package httpkit_test

import "os"

func mkdirAllOS(path string) error {
	return os.MkdirAll(path, 0755)
}

func writeFileBytesOS(path string, data []byte) error {
	return os.WriteFile(path, data, 0644)
}
