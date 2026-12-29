package standin

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Rates answers like the European Central Bank, for the last working days.
func Rates(w http.ResponseWriter, r *http.Request) {
	days := 10
	if strings.HasSuffix(r.URL.Path, "-daily.xml") {
		days = 1
	}
	fmt.Fprint(w, `<Envelope><subject>Reference rates</subject><Sender><name>European Central Bank</name></Sender><Cube>`)
	for day := time.Now().AddDate(0, 0, -1); days > 0; day = day.AddDate(0, 0, -1) {
		if day.Weekday() == time.Saturday || day.Weekday() == time.Sunday {
			continue
		}
		days--
		fmt.Fprintf(w, `<Cube time="%s">`, day.Format(time.DateOnly))
		for _, x := range strings.Fields("USD=1.1000 GBP=0.8400 CHF=0.9400 SEK=11.5000 JPY=165.00") {
			code, rate, _ := strings.Cut(x, "=")
			fmt.Fprintf(w, `<Cube currency="%s" rate="%s"/>`, code, rate)
		}
		fmt.Fprint(w, `</Cube>`)
	}
	fmt.Fprint(w, `</Cube></Envelope>`)
}
