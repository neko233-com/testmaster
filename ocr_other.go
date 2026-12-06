//go:build !windows

package main

import "fmt"

func runOCR([]byte) (OCRResult, error) {
	return OCRResult{}, fmt.Errorf("OCR is only available on Windows (Windows.Media.Ocr)")
}

func ocrAvailable() bool { return false }
