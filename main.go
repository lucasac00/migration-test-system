package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
)

func main() {
	initDB()

	http.Handle("/", http.FileServer(http.Dir("./static")))
	http.HandleFunc("/api/stock", stockHandler)
	http.HandleFunc("/api/ping", pingHandler)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Printf("Starting server on port %s", port)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		log.Fatal(err)
	}
}

func pingHandler(w http.ResponseWriter, r *http.Request) {
	if db != nil {
		sqlDB, err := db.DB()
		if err == nil {
			err = sqlDB.Ping()
			if err == nil {
				w.WriteHeader(http.StatusOK)
				w.Write([]byte(`{"status": "ok", "db": "connected"}`))
				return
			}
		}
	}
	w.WriteHeader(http.StatusInternalServerError)
	w.Write([]byte(`{"status": "error", "db": "disconnected"}`))
}

func stockHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	switch r.Method {
	case "GET":
		var items []StockItem
		db.Find(&items)
		json.NewEncoder(w).Encode(items)

	case "POST":
		var item StockItem
		if err := json.NewDecoder(r.Body).Decode(&item); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		db.Create(&item)
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(item)

	case "DELETE":
		id := r.URL.Query().Get("id")
		if id != "" {
			db.Delete(&StockItem{}, id)
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}
