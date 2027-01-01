package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const analyticsBOM = "\uFEFF"

type analyticsCSV struct {
	file    *exportBuffer
	writer  *csv.Writer
	columns []exportColumn
	fields  []string
	lines   int
}

func newAnalyticsCSV(file *exportBuffer) *analyticsCSV {
	w := csv.NewWriter(file)
	w.Comma = ';'
	return &analyticsCSV{file: file, writer: w}
}

func (c *analyticsCSV) header(columns []exportColumn) error {
	if _, err := c.file.Write([]byte(analyticsBOM)); err != nil {
		return err
	}
	c.columns = columns
	c.fields = make([]string, len(columns))
	for i, col := range columns {
		c.fields[i] = col.key
	}
	return c.writer.Write(c.fields)
}

// Защищаем всю исходную строку, включая пробелы, управляющие символы,
// неразрывные пробелы и невидимые метки направления письма перед формулой.
func csvText(value string) string {
	prefix := strings.TrimLeftFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	})
	first, _ := utf8.DecodeRuneInString(prefix)
	if strings.ContainsRune("=+-@＝＋－＠", first) {
		return "'" + value
	}
	return value
}

func (c *analyticsCSV) row(row exportRow) error {
	for i, col := range c.columns {
		value := row[col.key]
		if col.kind == exportText {
			value = csvText(value)
		}
		c.fields[i] = value
	}
	c.lines++
	return c.writer.Write(c.fields)
}

// Повторное последовательное чтение уже после закрытия снимка БД.
// Reader проверяет кавычки и число колонок каждой логической строки.
func (c *analyticsCSV) finish(ctx context.Context) error {
	c.writer.Flush()
	if err := c.writer.Error(); err != nil {
		return err
	}
	data := c.file.data.Bytes()
	if !bytes.HasPrefix(data, []byte(analyticsBOM)) || !utf8.Valid(data) {
		return errResultData
	}
	r := csv.NewReader(bytes.NewReader(data[len(analyticsBOM):]))
	r.Comma, r.ReuseRecord, r.FieldsPerRecord = ';', true, len(c.columns)
	for i, col := range c.columns {
		c.fields[i] = col.key
	}
	header, err := r.Read()
	if err != nil || !slices.Equal(header, c.fields) {
		return errResultData
	}
	for i := 0; ; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := r.Read()
		if err == io.EOF && i == c.lines {
			return nil
		}
		if err != nil {
			return errResultData
		}
	}
}
