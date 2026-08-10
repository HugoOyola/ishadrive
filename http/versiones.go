// Historial de versiones para ishadrive-files.
//
// La papelera cubre el borrado. Esto cubre lo otro, que en un taller de diseno
// pasa mas a menudo: abrir un archivo, modificarlo para otro cliente y guardar
// encima. El original desaparece sin que nadie lo borre, y hasta ahora eso no
// tenia vuelta atras.
//
// Antes de sobrescribir cualquier archivo se aparta una copia del contenido
// anterior en una carpeta oculta:
//
//	/.versiones/<huella de la ruta>/.origen        la ruta original, legible
//	/.versiones/<huella de la ruta>/1754300000000  el contenido de esa fecha
//
// La huella es un sha256 de la ruta y no la ruta misma porque los nombres de
// carpeta tienen limite de longitud y admiten menos caracteres que una ruta
// completa. El .origen guarda la ruta de verdad, para poder rastrear a mano
// desde el disco y para saber, al limpiar, si el archivo original sigue vivo.
package fbhttp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/afero"
)

const (
	carpetaVersiones     = "/.versiones"
	archivoOrigenVersion = ".origen"

	// Cuantas copias se conservan de cada archivo. Drive guarda mas, pero aqui
	// el disco es finito y son archivos de diseno, no documentos de texto:
	// quince pasos atras cubre de sobra el "devuelveme lo de ayer".
	versionesPorArchivo = 15

	diasEnVersiones = 30

	// Un archivo mas grande que esto no se versiona. Guardar quince copias de
	// un video de 4 GB llenaria el disco sin que nadie lo hubiera pedido.
	tamanoMaximoVersion = 512 << 20

	// Editando en OnlyOffice el guardado se dispara solo cada pocos segundos.
	// Sin esta espera, una tarde de trabajo llenaria el historial con una sola
	// sesion y expulsaria los puntos realmente utiles.
	intervaloEntreVersiones = 5 * time.Minute

	// Cada cuanto se buscan carpetas de versiones cuyo archivo ya no existe.
	intervaloLimpiezaVersiones = time.Hour
)

type versionGuardada struct {
	ID     string    `json:"id"`
	Fecha  time.Time `json:"fecha"`
	Tamano int64     `json:"tamano"`
}

// carpetaDeVersiones devuelve donde viven las copias de una ruta.
func carpetaDeVersiones(ruta string) string {
	suma := sha256.Sum256([]byte(ruta))
	return path.Join(carpetaVersiones, hex.EncodeToString(suma[:]))
}

// esRutaInterna dice si la ruta pertenece a la maquinaria de ishadrive-files.
// Nada de lo que hay ahi dentro se versiona: serian copias de copias.
func esRutaInterna(ruta string) bool {
	return strings.HasPrefix(ruta, carpetaVersiones) ||
		strings.HasPrefix(ruta, carpetaPapelera) ||
		ruta == archivoFavoritos
}

// --- guardado ----------------------------------------------------------------

// guardarVersion aparta el contenido actual antes de que algo lo pise.
//
// Se llama desde los dos sitios donde se escribe encima de un archivo: la
// subida normal y el guardado de OnlyOffice. Nunca devuelve error hacia
// arriba en esos puntos: fallar al archivar una copia no debe impedir que el
// usuario guarde su trabajo.
func guardarVersion(fs afero.Fs, ruta string) error {
	return archivarVersion(fs, ruta, false)
}

func archivarVersion(fs afero.Fs, ruta string, forzar bool) error {
	// Los archivos ocultos suelen ser temporales de otros programas.
	if esRutaInterna(ruta) || strings.HasPrefix(path.Base(ruta), ".") {
		return nil
	}

	info, err := fs.Stat(ruta)
	if err != nil || info.IsDir() {
		// No habia nada aqui: es un archivo nuevo, no hay version que guardar.
		return nil
	}
	if info.Size() > tamanoMaximoVersion {
		return nil
	}

	dir := carpetaDeVersiones(ruta)

	if !forzar {
		if ultima := fechaUltimaVersion(fs, dir); !ultima.IsZero() &&
			time.Since(ultima) < intervaloEntreVersiones {
			return nil
		}
	}

	if err := fs.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	// El .origen se reescribe cada vez: cuesta nada y asi sigue siendo
	// correcto aunque el archivo haya llegado aqui por rutas distintas.
	if err := afero.WriteFile(fs,
		path.Join(dir, archivoOrigenVersion), []byte(ruta+"\n"), 0o644); err != nil {
		return err
	}

	id := strconv.FormatInt(time.Now().UnixMilli(), 10)
	destino := path.Join(dir, id)

	if err := copiarArchivo(fs, ruta, destino); err != nil {
		_ = fs.Remove(destino)
		return err
	}

	podarVersiones(fs, dir)
	limpiarVersionesHuerfanas(fs)
	return nil
}

func copiarArchivo(fs afero.Fs, origen, destino string) error {
	entrada, err := fs.Open(origen)
	if err != nil {
		return err
	}
	defer entrada.Close()

	salida, err := fs.OpenFile(destino, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}

	_, err = io.Copy(salida, entrada)
	if cerrar := salida.Close(); err == nil {
		err = cerrar
	}
	return err
}

func fechaUltimaVersion(fs afero.Fs, dir string) time.Time {
	lista := leerVersiones(fs, dir)
	if len(lista) == 0 {
		return time.Time{}
	}
	return lista[0].Fecha
}

// leerVersiones devuelve las copias de una carpeta, de la mas nueva a la mas
// vieja.
func leerVersiones(fs afero.Fs, dir string) []versionGuardada {
	entradas, err := afero.ReadDir(fs, dir)
	if err != nil {
		return []versionGuardada{}
	}

	lista := []versionGuardada{}
	for _, e := range entradas {
		if e.IsDir() {
			continue
		}
		ms, err := strconv.ParseInt(e.Name(), 10, 64)
		if err != nil {
			// El .origen y cualquier cosa que no sea una marca de tiempo.
			continue
		}
		lista = append(lista, versionGuardada{
			ID:     e.Name(),
			Fecha:  time.UnixMilli(ms),
			Tamano: e.Size(),
		})
	}

	sort.Slice(lista, func(i, j int) bool {
		return lista[i].Fecha.After(lista[j].Fecha)
	})
	return lista
}

// podarVersiones deja solo las mas recientes y tira las caducadas.
func podarVersiones(fs afero.Fs, dir string) {
	lista := leerVersiones(fs, dir)
	limite := time.Now().AddDate(0, 0, -diasEnVersiones)

	for i, v := range lista {
		if i >= versionesPorArchivo || v.Fecha.Before(limite) {
			_ = fs.Remove(path.Join(dir, v.ID))
		}
	}
}

// --- limpieza de huerfanas ---------------------------------------------------

var (
	limpiezaMu      sync.Mutex
	ultimaLimpieza  time.Time
	limpiezaEnCurso bool
)

// limpiarVersionesHuerfanas tira el historial de archivos que ya no existen.
//
// Un archivo borrado de forma definitiva dejaria si no sus copias ahi para
// siempre. Se espera a que caduquen igual que las demas -treinta dias- por si
// vuelve desde la papelera: mientras tanto su historial le sigue esperando.
func limpiarVersionesHuerfanas(fs afero.Fs) {
	limpiezaMu.Lock()
	if limpiezaEnCurso || time.Since(ultimaLimpieza) < intervaloLimpiezaVersiones {
		limpiezaMu.Unlock()
		return
	}
	limpiezaEnCurso = true
	limpiezaMu.Unlock()

	go func() {
		defer func() {
			limpiezaMu.Lock()
			limpiezaEnCurso = false
			ultimaLimpieza = time.Now()
			limpiezaMu.Unlock()
		}()

		entradas, err := afero.ReadDir(fs, carpetaVersiones)
		if err != nil {
			return
		}

		limite := time.Now().AddDate(0, 0, -diasEnVersiones)
		for _, e := range entradas {
			if !e.IsDir() {
				continue
			}
			dir := path.Join(carpetaVersiones, e.Name())

			lista := leerVersiones(fs, dir)
			if len(lista) == 0 {
				_ = fs.RemoveAll(dir)
				continue
			}

			origen, err := afero.ReadFile(fs, path.Join(dir, archivoOrigenVersion))
			if err != nil {
				continue
			}
			if _, err := fs.Stat(strings.TrimSpace(string(origen))); err == nil {
				// El archivo sigue existiendo: su historial se queda.
				continue
			}
			if lista[0].Fecha.Before(limite) {
				_ = fs.RemoveAll(dir)
			}
		}
	}()
}

// --- rutas -------------------------------------------------------------------

var versionesGetHandler = withUser(func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	ruta := r.URL.Query().Get("ruta")
	if ruta == "" || !strings.HasPrefix(ruta, "/") {
		return http.StatusBadRequest, fmt.Errorf("falta la ruta")
	}
	if !d.Check(ruta) {
		return http.StatusForbidden, nil
	}

	lista := leerVersiones(d.user.Fs, carpetaDeVersiones(ruta))
	return renderJSON(w, r, lista)
})

var versionesDescargarHandler = withUser(func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	ruta := r.URL.Query().Get("ruta")
	id := r.URL.Query().Get("id")
	if ruta == "" || id == "" {
		return http.StatusBadRequest, fmt.Errorf("faltan datos")
	}
	if !d.Check(ruta) {
		return http.StatusForbidden, nil
	}
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return http.StatusBadRequest, fmt.Errorf("version no valida")
	}

	copia := path.Join(carpetaDeVersiones(ruta), id)
	fd, err := d.user.Fs.Open(copia)
	if err != nil {
		return http.StatusNotFound, err
	}
	defer fd.Close()

	info, err := fd.Stat()
	if err != nil {
		return errToStatus(err), err
	}

	nombre := path.Base(ruta)
	w.Header().Set("Content-Disposition",
		fmt.Sprintf(`attachment; filename*=utf-8''%s`, neturl.PathEscape(nombre)))
	http.ServeContent(w, r, nombre, info.ModTime(), fd)
	return 0, nil
})

var versionesRestaurarHandler = withUser(func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	var peticion struct {
		Ruta string `json:"ruta"`
		ID   string `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&peticion); err != nil {
		return http.StatusBadRequest, err
	}
	if peticion.Ruta == "" || peticion.ID == "" {
		return http.StatusBadRequest, fmt.Errorf("faltan datos")
	}
	if !d.user.Perm.Modify {
		return http.StatusForbidden, nil
	}
	if !d.Check(peticion.Ruta) {
		return http.StatusForbidden, nil
	}
	if _, err := strconv.ParseInt(peticion.ID, 10, 64); err != nil {
		return http.StatusBadRequest, fmt.Errorf("version no valida")
	}

	copia := path.Join(carpetaDeVersiones(peticion.Ruta), peticion.ID)
	if _, err := d.user.Fs.Stat(copia); err != nil {
		return http.StatusNotFound, err
	}

	// Restaurar tambien se puede deshacer: lo que hay ahora se archiva antes
	// de pisarlo. Se fuerza porque si no, volver a una version dos minutos
	// despues de guardar perderia el estado intermedio sin avisar.
	if err := archivarVersion(d.user.Fs, peticion.Ruta, true); err != nil {
		return http.StatusInternalServerError, err
	}

	// Se escribe en un temporal y se renombra, para que un corte a medias no
	// deje el archivo del usuario destrozado.
	temporal := peticion.Ruta + ".restaurando"
	if err := copiarArchivo(d.user.Fs, copia, temporal); err != nil {
		_ = d.user.Fs.Remove(temporal)
		return http.StatusInternalServerError, err
	}
	if err := d.user.Fs.Rename(temporal, peticion.Ruta); err != nil {
		_ = d.user.Fs.Remove(temporal)
		return http.StatusInternalServerError, err
	}

	return renderJSON(w, r, map[string]bool{"restaurado": true})
})
