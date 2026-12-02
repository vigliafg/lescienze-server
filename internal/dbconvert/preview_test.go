package dbconvert

import (
	"database/sql"
	"os"
	"testing"

	_ "modernc.org/sqlite"
)

func TestPreview(t *testing.T) {
	p := os.Getenv("LESCIENZE_SRC")
	if p == "" { t.Skip("LESCIENZE_SRC non impostato") }
	db, err := sql.Open("sqlite", p)
	if err != nil { t.Fatal(err) }
	defer db.Close()
	var title, abs, body []byte
	var atext string
	err = db.QueryRow(`SELECT a.Titolo, a.Abstract, r.TestoEsteso,
		(SELECT group_concat(Autore, ', ') FROM Autori au JOIN Articoli_Autori aa ON aa.IdAutore=au.Id WHERE aa.IdArticolo=a.Id)
		FROM Articoli a LEFT JOIN RicercaEstesa r ON r.IdArticolo=a.Id WHERE a.Id=1`).Scan(&title,&abs,&body,&atext)
	if err != nil { t.Fatal(err) }
	rawTitle := prettyTitle(smartDecode(title))
	rawAbs := cleanText(smartDecode(abs))
	out := normalizeBody(smartDecode(body), rawTitle, rawAbs, atext)
	if len(out) > 1200 { out = out[:1200] }
	t.Logf("TITLE=%q\nABS=%q\nAUTH=%q\nBODY=%q", rawTitle, rawAbs, atext, out[:60])
}
