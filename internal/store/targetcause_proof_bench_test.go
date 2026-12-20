package store

import "testing"

// 5000 rows' causes, the pair of each current: the sentence read as before the
// proof (BenchmarkCausesOf5000RowsRead), and the stored pair used with it
// (BenchmarkCausesOf5000RowsStored).
type benchRow struct {
	text, code, proof string
	data              []byte
}

func benchRows() []benchRow {
	texts := targetRulesCorpus()
	rows := make([]benchRow, 0, 5000)
	for i := 0; i < 5000; i++ {
		text := texts[i%len(texts)]
		code, data, proof := targetCauseStored(text)
		rows = append(rows, benchRow{text, code, proof, []byte(data)})
	}
	return rows
}

func BenchmarkCausesOf5000RowsRead(b *testing.B) {
	rows := benchRows()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, r := range rows {
			_ = targetCauseOf(r.text)
		}
	}
}

func BenchmarkCausesOf5000RowsStored(b *testing.B) {
	rows := benchRows()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, r := range rows {
			_ = targetCauseRead(r.text, r.code, r.data, r.proof)
		}
	}
}
