package vault

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"mime"
	"path"
	"strings"
)

var (
	// ErrFileNotXLSX: not an .xlsx workbook by name, declared type or content.
	ErrFileNotXLSX = errors.New("file is not an .xlsx workbook")
	// ErrFileHasMacros: the workbook carries macros or other active content
	// (VBA, Excel 4 macro sheets, ActiveX, embedded objects).
	ErrFileHasMacros = errors.New("workbook contains macros")
	// ErrFileHasExternalLinks: the workbook links to other workbooks or to
	// external data connections.
	ErrFileHasExternalLinks = errors.New("workbook links to external files")
)

// xlsxTypes are the declared content types a browser sends for an .xlsx: the
// real one, or a generic one where no spreadsheet program is installed.
var xlsxTypes = map[string]bool{
	"": true,
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet": true,
	"application/octet-stream":     true,
	"application/zip":              true,
	"application/x-zip-compressed": true,
}

// What a part IS comes from its declared content type — that, not its folder,
// is what a spreadsheet program goes by — so these markers in
// [Content_Types].xml decide. Lower case.
var (
	xlsxActiveTypes   = []string{"vbaproject", "macroenabled", "macrosheet", "activex", "oleobject"}
	xlsxExternalTypes = []string{"externallink", "connections"}
)

// maxContentTypes bounds [Content_Types].xml: a real one is a few KiB.
const maxContentTypes = 1 << 20

// CheckXLSX accepts only a plain .xlsx workbook: by extension, declared
// content type and ZIP structure, with no macros or other active content
// (ActiveX, embedded objects) and no links to other workbooks or data
// sources. It is what a guest's upload must pass: the file goes on to people
// who open it and to the import that reads it. Only the ZIP directory and the
// content-types part are read; nothing else is decompressed.
func CheckXLSX(name, contentType string, data []byte) error {
	if !strings.EqualFold(path.Ext(name), ".xlsx") {
		return ErrFileNotXLSX
	}
	if mt, _, err := mime.ParseMediaType(contentType); contentType != "" && (err != nil || !xlsxTypes[mt]) {
		return ErrFileNotXLSX
	}
	// The ZIP starts the file: bytes in front make it also something else to
	// another reader.
	if !bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return ErrFileNotXLSX
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return ErrFileNotXLSX
	}
	var types *zip.File
	seen := make(map[string]bool, len(zr.File))
	for _, f := range zr.File {
		n := strings.ToLower(f.Name)
		// Two parts of one name, or a backslash path: readers disagree on what
		// such a file contains, so what was checked may not be what is opened.
		if seen[n] || strings.Contains(n, `\`) {
			return ErrFileNotXLSX
		}
		seen[n] = true
		switch {
		case strings.HasSuffix(n, "vbaproject.bin"), strings.HasPrefix(n, "xl/macrosheets/"):
			return ErrFileHasMacros
		case strings.HasPrefix(n, "xl/externallinks/"):
			return ErrFileHasExternalLinks
		case n == "[content_types].xml":
			types = f
		}
	}
	if types == nil || !seen["xl/workbook.xml"] || types.UncompressedSize64 > maxContentTypes {
		return ErrFileNotXLSX
	}
	rc, err := types.Open()
	if err != nil {
		return ErrFileNotXLSX
	}
	defer rc.Close()
	raw, err := io.ReadAll(io.LimitReader(rc, maxContentTypes+1))
	if err != nil || len(raw) > maxContentTypes {
		return ErrFileNotXLSX
	}
	decl := strings.ToLower(string(raw))
	for _, m := range xlsxActiveTypes {
		if strings.Contains(decl, m) {
			return ErrFileHasMacros
		}
	}
	for _, m := range xlsxExternalTypes {
		if strings.Contains(decl, m) {
			return ErrFileHasExternalLinks
		}
	}
	return nil
}
