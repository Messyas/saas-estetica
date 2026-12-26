package payments_test

import (
	"fmt"
	"strings"
	"testing"

	"estetica/internal/payments"
)

func TestCRC16CCITTKnownVector(t *testing.T) {
	got := payments.CRC16CCITT([]byte("123456789"))
	if got != 0x29B1 {
		t.Fatalf("CRC16CCITT(\"123456789\") = 0x%04X, want 0x29B1", got)
	}
}

func TestBuildBRCodeStructureAndCRC(t *testing.T) {
	code, err := payments.BuildBRCode("clinica@exemplo.com.br", "Estúdio Aurora Estética", "São Paulo", "cl1-abc123", 15050)
	if err != nil {
		t.Fatalf("BuildBRCode: %v", err)
	}
	if !strings.HasPrefix(code, "000201") {
		t.Fatalf("missing payload format indicator: %s", code)
	}
	if !strings.Contains(code, "br.gov.bcb.pix") || !strings.Contains(code, "clinica@exemplo.com.br") {
		t.Fatalf("missing Pix merchant info: %s", code)
	}
	if !strings.Contains(code, "5406150.50") {
		t.Fatalf("missing formatted BRL amount 150.50: %s", code)
	}
	if !strings.Contains(code, "5923ESTUDIO AURORA ESTETICA") {
		t.Fatalf("expected diacritics stripped and uppercased merchant name: %s", code)
	}
	if !strings.Contains(code, "6009SAO PAULO") {
		t.Fatalf("expected diacritics stripped city: %s", code)
	}
	if !strings.Contains(code, "0509CL1ABC123") {
		t.Fatalf("expected sanitized txid: %s", code)
	}
	// Verify trailing CRC16 matches payload up to and including "6304".
	idx := strings.LastIndex(code, "6304")
	if idx < 0 || len(code) != idx+8 {
		t.Fatalf("invalid CRC footer: %s", code)
	}
	wantCRC := fmt.Sprintf("%04X", payments.CRC16CCITT([]byte(code[:idx+4])))
	if code[idx+4:] != wantCRC {
		t.Fatalf("CRC mismatch: got %s, want %s", code[idx+4:], wantCRC)
	}
}

func TestBuildBRCodeValidation(t *testing.T) {
	if _, err := payments.BuildBRCode("", "Estudio", "Manaus", "tx1", 100); err == nil {
		t.Fatal("expected empty pix key rejected")
	}
	if _, err := payments.BuildBRCode("key@example.com", "Estudio", "Manaus", "tx1", 0); err == nil {
		t.Fatal("expected zero amount rejected")
	}
	if _, err := payments.BuildBRCode("key\n@example.com", "Estudio", "Manaus", "tx1", 100); err == nil {
		t.Fatal("expected control char in pix key rejected")
	}
}

