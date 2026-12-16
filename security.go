package main

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	qr "github.com/skip2/go-qrcode"
	"golang.org/x/crypto/argon2"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

type Access struct{ Salt, Hash, Key []byte }

func random(n int) []byte { b := make([]byte, n); _, e := rand.Read(b); check(e); return b }
func hashPass(pass string, salt []byte) []byte {
	return argon2.IDKey([]byte(pass), salt, 2, 32*1024, 1, 32)
}
func setup() {
	if _, err := os.Stat("access.json"); !os.IsNotExist(err) {
		log.Fatal("access.json already exists")
	}
	scan := bufio.NewScanner(os.Stdin)
	if !scan.Scan() || len(scan.Text()) < 16 {
		log.Fatal("Минимум 16 символов")
	}
	a := Access{Salt: random(16), Key: random(20)}
	a.Hash = hashPass(scan.Text(), a.Salt)
	key := base32.StdEncoding.EncodeToString(a.Key)
	image, e := qr.New("otpauth://totp/Duo:duo?secret="+key+"&issuer=Duo", qr.Medium)
	check(e)
	b, e := json.Marshal(a)
	check(e)
	check(os.WriteFile("access.json", b, 0600))
	fmt.Println(image.ToSmallString(false))
	fmt.Println("TOTP (хранить отдельно):", key)
}
func snapshot() {
	db, e := sql.Open("sqlite3", "file:old.db?mode=ro&_busy_timeout=5000")
	check(e)
	defer db.Close()
	if _, e = os.Stat("duo.db"); !os.IsNotExist(e) {
		log.Fatal("duo.db exists")
	}
	_, e = db.Exec("VACUUM INTO 'duo.db'")
	check(e)
	dst, err := sql.Open("sqlite3", "duo.db")
	check(err)
	defer dst.Close()
	_, err = dst.Exec("UPDATE jobs SET data=json_set(data,'$.State','paused') WHERE json_extract(data,'$.State') IN ('queued','running')")
	check(err)
}
func otp(key []byte, n int64) string {
	h := hmac.New(sha1.New, key)
	h.Write(binary.BigEndian.AppendUint64(nil, uint64(n)))
	sum := h.Sum(nil)
	offset := sum[len(sum)-1] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(sum[offset:])&0x7fffffff)%1000000)
}
func digest(t string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(t))) }
func secure(db *sql.DB, raw string, next http.Handler) http.Handler {
	var a Access
	check(json.Unmarshal([]byte(raw), &a))
	if len(a.Key) != 20 || len(a.Salt) != 16 || len(a.Hash) != 32 {
		log.Fatal("bad access file")
	}
	_, e := db.Exec("CREATE TABLE IF NOT EXISTS sessions(id TEXT PRIMARY KEY, expires INTEGER); CREATE TABLE IF NOT EXISTS used(step INTEGER PRIMARY KEY)")
	check(e)
	var gate sync.Mutex
	guard := new(loginGuard)
	const name = "__Host-duo"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != "GET" && r.Method != "HEAD" && (r.Header.Get("X-Duo") != "1" || r.Header.Get("Origin") != "https://"+os.Getenv("DOMAIN")) {
			http.Error(w, "Origin", 403)
			return
		}
		now := time.Now()
		if r.URL.Path == "/session" && r.Method == "POST" {
			var q struct{ Password, Code string }
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&q) != nil {
				http.Error(w, "Неверный ввод", 400)
				return
			}
			if !gate.TryLock() {
				http.Error(w, "Повторите позже", 429)
				return
			}
			defer gate.Unlock()
			r.SetBasicAuth("duo", q.Password)
			if !guard.validate(w, r, now, func(_ string, p string) bool {
				// Пароль проверяется всегда, чтобы время ответа не выдавало верный TOTP-код.
				passOK := subtle.ConstantTimeCompare(hashPass(p, a.Salt), a.Hash) == 1
				step := now.Unix() / 30
				match := int64(-1)
				for _, n := range []int64{step, step - 1, step + 1} {
					if hmac.Equal([]byte(otp(a.Key, n)), []byte(q.Code)) {
						match = n
					}
				}
				if !passOK || match < 0 {
					return false
				}
				_, err := db.Exec("INSERT INTO used VALUES(?)", match)
				return err == nil
			}) {
				return
			}
			token := hex.EncodeToString(random(32))
			db.Exec("DELETE FROM sessions WHERE expires<=?", now.Unix())
			db.Exec("DELETE FROM used WHERE step<?", now.Unix()/30-2)
			if _, e := db.Exec("INSERT INTO sessions VALUES(?,?)", digest(token), now.Add(24*time.Hour).Unix()); e != nil {
				internal(w, "session", e)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: name, Value: token, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: 86400})
			w.WriteHeader(204)
			return
		}
		if r.URL.Path == "/" || strings.HasPrefix(r.URL.Path, "/assets/") {
			next.ServeHTTP(w, r)
			return
		}
		c, err := r.Cookie(name)
		if err != nil {
			http.Error(w, "Войдите в Duo", 401)
			return
		}
		var expires int64
		if db.QueryRow("SELECT expires FROM sessions WHERE id=?", digest(c.Value)).Scan(&expires) != nil || expires <= now.Unix() {
			http.Error(w, "Войдите в Duo", 401)
			return
		}
		if r.URL.Path == "/logout" && r.Method == "POST" {
			if _, e := db.Exec("DELETE FROM sessions"); e != nil {
				internal(w, "logout", e)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: name, Path: "/", Secure: true, HttpOnly: true, MaxAge: -1})
			w.WriteHeader(204)
			return
		}
		next.ServeHTTP(w, r)
	})
}
