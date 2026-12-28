package remote

import (
	"fmt"

	"rsc.io/qr"
)

// Squares are the rows of a QR code, with 1 for a dark square and 0 for a light one, and without the light
// edge that belongs around it.
func Squares(text string) ([]string, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil, fmt.Errorf("remote: %w", err)
	}
	rows := make([]string, code.Size)
	for y := range rows {
		row := make([]byte, code.Size)
		for x := range row {
			row[x] = '0'
			if code.Black(x, y) {
				row[x] = '1'
			}
		}
		rows[y] = string(row)
	}
	return rows, nil
}
