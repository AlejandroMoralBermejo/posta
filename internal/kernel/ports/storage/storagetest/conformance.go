// Package storagetest es la batería de conformidad del puerto de
// almacenamiento. Toda implementación de storage.Storage la ejecuta con
// Run; así el adaptador falso y el real se comportan igual.
package storagetest

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/errs/errstest"
	"github.com/AlejandroMoralBermejo/posta/internal/kernel/ports/storage"
)

// Clock es un reloj controlado por la batería: cada lectura avanza un
// segundo, así los tiempos son deterministas y estrictamente crecientes.
type Clock struct{ t time.Time }

// NewClock crea un reloj que empieza en una fecha fija.
func NewClock() *Clock { return &Clock{t: time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)} }

// Now devuelve la hora actual y avanza un segundo.
func (c *Clock) Now() time.Time { c.t = c.t.Add(time.Second); return c.t }

// Factory crea un almacenamiento vacío que usa el reloj dado. El
// almacenamiento se cierra al terminar el test.
type Factory func(t *testing.T, now func() time.Time) storage.Storage

var ctx = context.Background()

func open(t *testing.T, f Factory) storage.Storage {
	t.Helper()
	s := f(t, NewClock().Now)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func obs(title, content string) storage.NewObservation {
	return storage.NewObservation{Title: title, Content: content, Project: "posta"}
}

func mustSave(t *testing.T, s storage.Storage, in storage.NewObservation) storage.Observation {
	t.Helper()
	o, err := s.Save(ctx, in)
	if err != nil {
		t.Fatalf("Save(%q): %v", in.Title, err)
	}
	return o
}

func titles(os []storage.Observation) string {
	out := make([]string, len(os))
	for i, o := range os {
		out[i] = o.Title
	}
	return fmt.Sprint(out)
}

// Run ejecuta la batería completa.
func Run(t *testing.T, f Factory) {
	t.Run("SaveAndGetRoundTrip", func(t *testing.T) { saveAndGet(t, f) })
	t.Run("InvalidInputIsRejected", func(t *testing.T) { invalidInput(t, f) })
	t.Run("MissingObservationIsNotFound", func(t *testing.T) { missing(t, f) })
	t.Run("TopicKeyUpsertKeepsRevisions", func(t *testing.T) { topicUpsert(t, f) })
	t.Run("TopicKeyIsScopedByProjectScopeAndOrigin", func(t *testing.T) { topicScoping(t, f) })
	t.Run("UpdateByIDKeepsRevisions", func(t *testing.T) { updateByID(t, f) })
	t.Run("DeleteIsSoftAndHidesFromSearch", func(t *testing.T) { softDelete(t, f) })
	t.Run("SearchMatchesAllWordsIgnoringCaseAndAccents", func(t *testing.T) { searchWords(t, f) })
	t.Run("SearchFiltersOrdersAndLimits", func(t *testing.T) { searchFilters(t, f) })
	t.Run("SessionsLifecycle", func(t *testing.T) { sessions(t, f) })
	t.Run("RenameProjectMovesMemoriesAndSessions", func(t *testing.T) { renameProject(t, f) })
	t.Run("PinAndPurgeVolatile", func(t *testing.T) { pinAndPurge(t, f) })
}

func saveAndGet(t *testing.T, f Factory) {
	s := open(t, f)
	in := obs("Cómo compilar en Windows", "make cross con CGO_ENABLED=0")
	in.Person = "alejandro"
	got := mustSave(t, s, in)

	if got.ID == 0 || got.Revision != 1 || got.Type != "note" || got.Scope != storage.ScopeProject ||
		got.Origin != storage.OriginLocal || got.Person != "alejandro" || got.Volatile || got.Pinned {
		t.Fatalf("valores por defecto incorrectos: %+v", got)
	}
	if got.CreatedAt.IsZero() || !got.CreatedAt.Equal(got.UpdatedAt) {
		t.Fatalf("tiempos incorrectos: %+v", got)
	}
	back, err := s.Get(ctx, got.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%+v", back) != fmt.Sprintf("%+v", got) {
		t.Fatalf("Get devuelve otra cosa:\n got %+v\nwant %+v", back, got)
	}

	recv := obs("Traspaso", "estado actual")
	recv.Origin, recv.Person, recv.BootID, recv.Volatile = "linux-portatil", "alejandro", "boot-1", true
	r := mustSave(t, s, recv)
	if r.Origin != "linux-portatil" || r.BootID != "boot-1" || !r.Volatile {
		t.Fatalf("origen y arranque no persistidos: %+v", r)
	}
}

func invalidInput(t *testing.T, f Factory) {
	s := open(t, f)
	cases := map[string]storage.NewObservation{
		"sin título":           {Content: "c", Project: "p"},
		"sin contenido":        {Title: "t", Content: "  ", Project: "p"},
		"sin proyecto":         {Title: "t", Content: "c"},
		"ámbito inválido":      {Title: "t", Content: "c", Project: "p", Scope: "global"},
		"volátil sin arranque": {Title: "t", Content: "c", Project: "p", Volatile: true},
	}
	for name, in := range cases {
		_, err := s.Save(ctx, in)
		t.Run(name, func(t *testing.T) { errstest.AssertCode(t, err, errs.StorageInvalid) })
	}
	in := obs("t", "c")
	in.SessionID = "no-existe"
	_, err := s.Save(ctx, in)
	errstest.AssertCode(t, err, errs.StorageNotFound)
}

func missing(t *testing.T, f Factory) {
	s := open(t, f)
	_, err := s.Get(ctx, 999)
	errstest.AssertCode(t, err, errs.StorageNotFound)
	_, err = s.Revisions(ctx, 999)
	errstest.AssertCode(t, err, errs.StorageNotFound)
	errstest.AssertCode(t, s.Delete(ctx, 999), errs.StorageNotFound)
	errstest.AssertCode(t, s.Pin(ctx, 999), errs.StorageNotFound)
}

func topicUpsert(t *testing.T, f Factory) {
	s := open(t, f)
	in := obs("Compilación v1", "primera versión")
	in.TopicKey = "build/windows"
	first := mustSave(t, s, in)

	in.Title, in.Content, in.Type = "Compilación v2", "segunda versión", "decision"
	second := mustSave(t, s, in)

	if second.ID != first.ID || second.Revision != 2 || second.Title != "Compilación v2" || second.Type != "decision" {
		t.Fatalf("el upsert no actualizó la misma memoria: %+v", second)
	}
	if !second.CreatedAt.Equal(first.CreatedAt) || !second.UpdatedAt.After(first.UpdatedAt) {
		t.Fatalf("tiempos del upsert incorrectos: first=%+v second=%+v", first, second)
	}
	revs, err := s.Revisions(ctx, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(revs) != 1 || revs[0].Revision != 1 || revs[0].Title != "Compilación v1" ||
		revs[0].Content != "primera versión" || !revs[0].At.Equal(first.UpdatedAt) {
		t.Fatalf("historial incorrecto: %+v", revs)
	}
}

func topicScoping(t *testing.T, f Factory) {
	s := open(t, f)
	base := obs("base", "c")
	base.TopicKey = "tema"
	a := mustSave(t, s, base)

	variants := []func(*storage.NewObservation){
		func(o *storage.NewObservation) { o.Project = "otro" },
		func(o *storage.NewObservation) { o.Scope = storage.ScopePersonal },
		func(o *storage.NewObservation) { o.Origin, o.BootID, o.Volatile = "windows", "b", true },
	}
	for i, mod := range variants {
		in := base
		mod(&in)
		if o := mustSave(t, s, in); o.ID == a.ID {
			t.Fatalf("variante %d sobrescribió la memoria local del mismo tema", i)
		}
	}
	if got, _ := s.Get(ctx, a.ID); got.Revision != 1 {
		t.Fatalf("la memoria original cambió: %+v", got)
	}
}

func softDelete(t *testing.T, f Factory) {
	s := open(t, f)
	o := mustSave(t, s, obs("borrable", "texto único zarzamora"))
	if err := s.Delete(ctx, o.ID); err != nil {
		t.Fatal(err)
	}
	_, err := s.Get(ctx, o.ID)
	errstest.AssertCode(t, err, errs.StorageNotFound)
	errstest.AssertCode(t, s.Delete(ctx, o.ID), errs.StorageNotFound)
	if res, err := s.Search(ctx, storage.Query{Text: "zarzamora"}); err != nil || len(res) != 0 {
		t.Fatalf("la memoria borrada aparece en la búsqueda: %v %v", titles(res), err)
	}
	// Un tema borrado puede volver a crearse como memoria nueva.
	in := obs("t1", "c")
	in.TopicKey = "k"
	a := mustSave(t, s, in)
	_ = s.Delete(ctx, a.ID)
	if b := mustSave(t, s, in); b.ID == a.ID || b.Revision != 1 {
		t.Fatalf("el tema borrado no creó una memoria nueva: %+v", b)
	}
}

func searchWords(t *testing.T, f Factory) {
	s := open(t, f)
	mustSave(t, s, obs("Camión de reparto", "lleva paquetes al almacén"))
	mustSave(t, s, obs("Bicicleta", "lleva cartas"))
	mustSave(t, s, obs("Furgoneta", "reparto urbano rápido"))

	cases := []struct{ q, want string }{
		{"camion", "[Camión de reparto]"},
		{"CAMIÓN almacen", "[Camión de reparto]"},
		{"reparto", "[Furgoneta Camión de reparto]"},
		{"lleva", "[Bicicleta Camión de reparto]"},
		{"lleva rápido", "[]"},
		{"paque", "[Camión de reparto]"},
	}
	for _, tc := range cases {
		res, err := s.Search(ctx, storage.Query{Text: tc.q})
		if err != nil {
			t.Fatalf("%q: %v", tc.q, err)
		}
		if got := titles(res); got != tc.want {
			t.Errorf("Search(%q) = %s, se esperaba %s", tc.q, got, tc.want)
		}
	}
}

func searchFilters(t *testing.T, f Factory) {
	s := open(t, f)
	for i := 1; i <= 5; i++ {
		in := obs(fmt.Sprintf("n%d", i), "común")
		if i%2 == 0 {
			in.Type = "decision"
		}
		mustSave(t, s, in)
	}
	other := obs("ajeno", "común")
	other.Project = "otro"
	mustSave(t, s, other)

	check := func(q storage.Query, want string) {
		t.Helper()
		res, err := s.Search(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if got := titles(res); got != want {
			t.Errorf("Search(%+v) = %s, se esperaba %s", q, got, want)
		}
	}
	check(storage.Query{Project: "posta"}, "[n5 n4 n3 n2 n1]")
	check(storage.Query{Text: "común", Project: "posta", Type: "decision"}, "[n4 n2]")
	check(storage.Query{Project: "posta", Limit: 2}, "[n5 n4]")
	check(storage.Query{Text: "común", Limit: 1}, "[ajeno]")
}

func sessions(t *testing.T, f Factory) {
	s := open(t, f)
	sess := storage.Session{ID: "s1", Project: "posta", Agent: "claude-code"}
	if err := s.StartSession(ctx, sess); err != nil {
		t.Fatal(err)
	}
	errstest.AssertCode(t, s.StartSession(ctx, sess), errs.StorageConflict)
	errstest.AssertCode(t, s.StartSession(ctx, storage.Session{Project: "p"}), errs.StorageInvalid)

	got, err := s.Session(ctx, "s1")
	if err != nil || got.StartedAt.IsZero() || !got.EndedAt.IsZero() || got.Agent != "claude-code" {
		t.Fatalf("sesión abierta incorrecta: %+v %v", got, err)
	}
	in := obs("dentro de la sesión", "c")
	in.SessionID = "s1"
	if o := mustSave(t, s, in); o.SessionID != "s1" {
		t.Fatalf("SessionID no persistido: %+v", o)
	}
	if err := s.EndSession(ctx, "s1", "resumen"); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Session(ctx, "s1")
	if got.EndedAt.IsZero() || !got.EndedAt.After(got.StartedAt) || got.Summary != "resumen" {
		t.Fatalf("sesión cerrada incorrecta: %+v", got)
	}
	errstest.AssertCode(t, s.EndSession(ctx, "s1", "otra vez"), errs.StorageConflict)
	errstest.AssertCode(t, s.EndSession(ctx, "nope", ""), errs.StorageNotFound)
	_, err = s.Session(ctx, "nope")
	errstest.AssertCode(t, err, errs.StorageNotFound)
}

func pinAndPurge(t *testing.T, f Factory) {
	s := open(t, f)
	recv := func(title, boot string) storage.Observation {
		in := obs(title, "recibido")
		in.Origin, in.BootID, in.Volatile = "linux", boot, true
		return mustSave(t, s, in)
	}
	old := recv("viejo", "boot-A")
	kept := recv("fijado", "boot-A")
	current := recv("actual", "boot-B")
	local := mustSave(t, s, obs("local", "propio"))

	if err := s.Pin(ctx, kept.ID); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.Get(ctx, kept.ID); !p.Pinned || p.Volatile {
		t.Fatalf("Pin no la hizo permanente: %+v", p)
	}
	n, err := s.PurgeVolatile(ctx, "boot-B")
	if err != nil || n != 1 {
		t.Fatalf("PurgeVolatile = %d, %v; se esperaba 1", n, err)
	}
	_, err = s.Get(ctx, old.ID)
	errstest.AssertCode(t, err, errs.StorageNotFound)
	for _, id := range []int64{kept.ID, current.ID, local.ID} {
		if _, err := s.Get(ctx, id); err != nil {
			t.Errorf("la purga borró %d: %v", id, err)
		}
	}
	if n, _ := s.PurgeVolatile(ctx, "boot-B"); n != 0 {
		t.Fatalf("una segunda purga borró %d", n)
	}
}

func ptr(s string) *string { return &s }

func updateByID(t *testing.T, f Factory) {
	s := open(t, f)
	o := mustSave(t, s, obs("original", "texto viejo"))

	up, err := s.Update(ctx, o.ID, storage.Patch{Content: ptr("texto nuevo")})
	if err != nil {
		t.Fatal(err)
	}
	if up.ID != o.ID || up.Title != "original" || up.Content != "texto nuevo" || up.Revision != 2 ||
		!up.UpdatedAt.After(o.UpdatedAt) || !up.CreatedAt.Equal(o.CreatedAt) {
		t.Fatalf("Update incorrecto: %+v", up)
	}
	if res, _ := s.Search(ctx, storage.Query{Text: "nuevo"}); len(res) != 1 {
		t.Fatalf("el índice no refleja el contenido nuevo: %v", titles(res))
	}
	if res, _ := s.Search(ctx, storage.Query{Text: "viejo"}); len(res) != 0 {
		t.Fatalf("el índice conserva el contenido viejo: %v", titles(res))
	}
	// Cambiar solo el tipo no crea revisión.
	typed, err := s.Update(ctx, o.ID, storage.Patch{Type: ptr("decision")})
	if err != nil || typed.Type != "decision" || typed.Revision != 2 {
		t.Fatalf("cambio de tipo: %+v, %v", typed, err)
	}
	revs, _ := s.Revisions(ctx, o.ID)
	if len(revs) != 1 || revs[0].Content != "texto viejo" {
		t.Fatalf("historial: %+v", revs)
	}
	_, err = s.Update(ctx, o.ID, storage.Patch{})
	errstest.AssertCode(t, err, errs.StorageInvalid)
	_, err = s.Update(ctx, o.ID, storage.Patch{Title: ptr("  ")})
	errstest.AssertCode(t, err, errs.StorageInvalid)
	_, err = s.Update(ctx, 999, storage.Patch{Title: ptr("x")})
	errstest.AssertCode(t, err, errs.StorageNotFound)
}

func renameProject(t *testing.T, f Factory) {
	s := open(t, f)
	if err := s.StartSession(ctx, storage.Session{ID: "s-old", Project: "viejo"}); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"a", "b"} {
		in := obs(title, "c")
		in.Project = "viejo"
		mustSave(t, s, in)
	}
	existing := obs("ya estaba", "c")
	existing.Project = "nuevo"
	mustSave(t, s, existing)
	gone := obs("borrada", "c")
	gone.Project = "viejo"
	_ = s.Delete(ctx, mustSave(t, s, gone).ID)

	n, err := s.RenameProject(ctx, "viejo", "nuevo")
	if err != nil || n != 3 { // 2 activas + 1 borrada
		t.Fatalf("RenameProject = %d, %v; se esperaba 3", n, err)
	}
	if res, _ := s.Search(ctx, storage.Query{Project: "nuevo"}); titles(res) != "[ya estaba b a]" {
		t.Fatalf("proyecto fusionado: %s", titles(res))
	}
	if res, _ := s.Search(ctx, storage.Query{Project: "viejo"}); len(res) != 0 {
		t.Fatalf("quedaron memorias en el proyecto viejo: %s", titles(res))
	}
	if sess, _ := s.Session(ctx, "s-old"); sess.Project != "nuevo" {
		t.Fatalf("la sesión no se movió: %+v", sess)
	}
	_, err = s.RenameProject(ctx, "x", "x")
	errstest.AssertCode(t, err, errs.StorageInvalid)
	_, err = s.RenameProject(ctx, "", "x")
	errstest.AssertCode(t, err, errs.StorageInvalid)
}
