package payments

import (
	"fmt"
	"strings"
	"unicode"

	"estetica/internal/platform/fault"
)

func tlv(id, value string) string {
	return fmt.Sprintf("%s%02d%s", id, len(value), value)
}

var accentFold = strings.NewReplacer(
	"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a",
	"Á", "A", "À", "A", "Â", "A", "Ã", "A", "Ä", "A",
	"é", "e", "è", "e", "ê", "e", "ë", "e",
	"É", "E", "È", "E", "Ê", "E", "Ë", "E",
	"í", "i", "ì", "i", "î", "i", "ï", "i",
	"Í", "I", "Ì", "I", "Î", "I", "Ï", "I",
	"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o",
	"Ó", "O", "Ò", "O", "Ô", "O", "Õ", "O", "Ö", "O",
	"ú", "u", "ù", "u", "û", "u", "ü", "u",
	"Ú", "U", "Ù", "U", "Û", "U", "Ü", "U",
	"ç", "c", "Ç", "C", "ñ", "n", "Ñ", "N",
)

func cleanEMVText(raw string, maxLen int, fallback string) string {
	folded := accentFold.Replace(strings.TrimSpace(raw))
	var b strings.Builder
	for _, r := range folded {
		if r >= 0x20 && r <= 0x7E {
			b.WriteRune(unicode.ToUpper(r))
		}
		if b.Len() >= maxLen {
			break
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return fallback
	}
	return out
}

func cleanTxID(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(unicode.ToUpper(r))
		}
		if b.Len() >= 25 {
			break
		}
	}
	if b.Len() == 0 {
		return "***"
	}
	return b.String()
}

// CRC16CCITT computes CRC-16/CCITT-FALSE (poly 0x1021, init 0xFFFF) as required by Banco Central BRCode.
func CRC16CCITT(data []byte) uint16 {
	var crc uint16 = 0xFFFF
	for _, b := range data {
		crc ^= uint16(b) << 8
		for range 8 {
			if crc&0x8000 != 0 {
				crc = (crc << 1) ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// BuildBRCode constructs an EMVCo static Pix Copy-and-Paste payload conforming to Banco Central do Brasil specs.
func BuildBRCode(pixKey, merchantName, merchantCity, txID string, amountCents int64) (string, error) {
	const op = "payments.build_brcode"
	key := strings.TrimSpace(pixKey)
	if key == "" || len(key) > 77 {
		return "", fault.New(fault.CodeInvalidForm, op, 400, nil)
	}
	for _, r := range key {
		if r < 0x20 || r > 0x7E {
			return "", fault.New(fault.CodeInvalidForm, op, 400, nil)
		}
	}
	if amountCents <= 0 {
		return "", fault.New(fault.CodeInvalidMoney, op, 400, nil)
	}

	name := cleanEMVText(merchantName, 25, "ESTUDIO")
	city := cleanEMVText(merchantCity, 15, "BRASIL")
	tx := cleanTxID(txID)
	amount := fmt.Sprintf("%d.%02d", amountCents/100, amountCents%100)

	gui := tlv("00", "br.gov.bcb.pix")
	keyField := tlv("01", key)
	merchantInfo := tlv("26", gui+keyField)
	additional := tlv("62", tlv("05", tx))

	payload := tlv("00", "01") +
		merchantInfo +
		tlv("52", "0000") +
		tlv("53", "986") +
		tlv("54", amount) +
		tlv("58", "BR") +
		tlv("59", name) +
		tlv("60", city) +
		additional +
		"6304"

	crc := CRC16CCITT([]byte(payload))
	return fmt.Sprintf("%s%04X", payload, crc), nil
}

