// Command serve runs the stand-in for Stripe on a port of this computer, and at
// /bank/ the one for the exchange rates of the European Central Bank:
//
//	go run ./tests/standin/serve 8482 http://127.0.0.1:8481/api/payments/stripe
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"

	"github.com/ckluis/binnenkern-erp/tests/standin"
)

func main() {
	if len(os.Args) < 2 {
		log.Fatal("say on which port, and where the messages go")
	}
	s := standin.New()
	if len(os.Args) > 2 {
		s.Hook = os.Args[2]
	}
	fmt.Println("Key for the Payments page:", standin.Key)
	fmt.Println("Secret for messages:      ", standin.Secret)
	mux := http.NewServeMux()
	mux.Handle("/", s)
	mux.HandleFunc("/bank/", standin.Rates)
	log.Fatal(http.ListenAndServe("127.0.0.1:"+os.Args[1], mux))
}
