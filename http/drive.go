// Recientes y favoritos para ishadrive-files.
//
// Dos vistas que la gente da por sentadas viniendo de Drive y que el proyecto
// original no trae: lo ultimo que se movio, y lo que uno marca para tenerlo a
// mano.
//
// Los favoritos se guardan en un archivo oculto dentro del espacio de cada
// usuario, igual que la papelera. Asi no hay que migrar la base de datos
// existente, cada quien lleva los suyos, y si algun dia hay que mirarlos desde
// el disco siguen siendo texto legible.
package fbhttp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/afero"

	"github.com/filebrowser/filebrowser/v2/files"
)

const (
	archivoFavoritos = "/.favoritos"

	// Recorrer el arbol entero cuesta, y una carpeta con 100,000 archivos no
	// cambia de un segundo a otro. Se reutiliza el resultado un minuto.
	vidaCacheRecientes = time.Minute

	recientesPorDefecto = 50
	recientesMaximo     = 200
)

// construirListado arma una respuesta con la misma forma que la de una
// carpeta normal. Asi Recientes y Destacados se dibujan con el listado de
// siempre -mismas tarjetas, mismo menu, misma seleccion- en vez de con una
// pantalla propia que nunca terminaria de comportarse igual.
func construirListado(d *data, rutas []string, nombre string) *files.FileInfo {
	items := []*files.FileInfo{}
	for _, ruta := range rutas {
		info, err := files.NewFileInfo(&files.FileOptions{
			Fs:     d.user.Fs,
			Path:   ruta,
			Modify: d.user.Perm.Modify,
			// Expand es lo que dispara la deteccion del tipo. Sin el, los
			// archivos llegan sin tipo y la cuadricula no pide miniatura.
			Expand:     true,
			ReadHeader: d.server.TypeDetectionByHeader,
			Checker:    d,
		})
		if err != nil {
			continue
		}
		items = append(items, info)
	}

	return &files.FileInfo{
		Path:  "/",
		Name:  nombre,
		IsDir: true,
		Listing: &files.Listing{
			Items:    items,
			NumDirs:  0,
			NumFiles: len(items),
			Sorting:  d.user.Sorting,
		},
	}
}

type rutaConFecha struct {
	ruta   string
	cuando time.Time
}

// --- cache de recientes ------------------------------------------------------

type cacheRecientes struct {
	sync.Mutex
	porUsuario map[uint]entradaCache
}

type entradaCache struct {
	lista  []rutaConFecha
	cuando time.Time
}

var recientes = cacheRecientes{porUsuario: map[uint]entradaCache{}}

func (c *cacheRecientes) obtener(id uint) ([]rutaConFecha, bool) {
	c.Lock()
	defer c.Unlock()
	e, ok := c.porUsuario[id]
	if !ok || time.Since(e.cuando) > vidaCacheRecientes {
		return nil, false
	}
	return e.lista, true
}

func (c *cacheRecientes) guardar(id uint, lista []rutaConFecha) {
	c.Lock()
	defer c.Unlock()
	c.porUsuario[id] = entradaCache{lista: lista, cuando: time.Now()}
}

// --- recientes ---------------------------------------------------------------

var recientesGetHandler = withUser(func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	limite := recientesPorDefecto
	if v := r.URL.Query().Get("limite"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limite = n
		}
	}
	if limite > recientesMaximo {
		limite = recientesMaximo
	}

	lista, ok := recientes.obtener(d.user.ID)
	if !ok {
		lista = recorrerRecientes(d, recientesMaximo)
		recientes.guardar(d.user.ID, lista)
	}

	if len(lista) > limite {
		lista = lista[:limite]
	}

	rutas := make([]string, 0, len(lista))
	for _, e := range lista {
		rutas = append(rutas, e.ruta)
	}
	return renderJSON(w, r, construirListado(d, rutas, "Recientes"))
})

func recorrerRecientes(d *data, tope int) []rutaConFecha {
	encontrados := []rutaConFecha{}

	_ = afero.Walk(d.user.Fs, "/", func(ruta string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}

		nombre := info.Name()

		// La papelera y lo oculto no cuentan como actividad reciente.
		if info.IsDir() {
			if nombre == ".papelera" || (strings.HasPrefix(nombre, ".") && ruta != "/") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(nombre, ".") {
			return nil
		}
		if !d.Check(ruta) {
			return nil
		}

		encontrados = append(encontrados, rutaConFecha{ruta: ruta, cuando: info.ModTime()})
		return nil
	})

	sort.Slice(encontrados, func(i, j int) bool {
		return encontrados[i].cuando.After(encontrados[j].cuando)
	})
	if len(encontrados) > tope {
		encontrados = encontrados[:tope]
	}
	return encontrados
}

// --- favoritos ---------------------------------------------------------------

func leerFavoritos(fs afero.Fs) []string {
	fd, err := fs.Open(archivoFavoritos)
	if err != nil {
		return []string{}
	}
	defer fd.Close()

	rutas := []string{}
	lector := bufio.NewScanner(io.LimitReader(fd, 1<<20))
	for lector.Scan() {
		linea := strings.TrimSpace(lector.Text())
		if linea != "" {
			rutas = append(rutas, linea)
		}
	}
	return rutas
}

func escribirFavoritos(fs afero.Fs, rutas []string) error {
	fd, err := fs.OpenFile(archivoFavoritos, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer fd.Close()
	for _, ruta := range rutas {
		if _, err := fd.WriteString(ruta + "\n"); err != nil {
			return err
		}
	}
	return nil
}

var favoritosGetHandler = withUser(func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	cambio := false
	vigentes := []string{}

	for _, ruta := range leerFavoritos(d.user.Fs) {
		if _, err := d.user.Fs.Stat(ruta); err != nil {
			// Lo marcado ya no existe: se cae solo de la lista.
			cambio = true
			continue
		}
		vigentes = append(vigentes, ruta)
	}

	if cambio {
		_ = escribirFavoritos(d.user.Fs, vigentes)
	}
	return renderJSON(w, r, construirListado(d, vigentes, "Destacados"))
})

var favoritosPostHandler = withUser(func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	var peticion struct {
		Ruta string `json:"ruta"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&peticion); err != nil {
		return http.StatusBadRequest, err
	}
	if peticion.Ruta == "" || !strings.HasPrefix(peticion.Ruta, "/") {
		return http.StatusBadRequest, fmt.Errorf("ruta no valida")
	}
	if !d.Check(peticion.Ruta) {
		return http.StatusForbidden, nil
	}
	if _, err := d.user.Fs.Stat(peticion.Ruta); err != nil {
		return http.StatusNotFound, err
	}

	rutas := leerFavoritos(d.user.Fs)
	for _, ruta := range rutas {
		if ruta == peticion.Ruta {
			// Ya estaba: no es un error, simplemente no se duplica.
			return renderJSON(w, r, map[string]bool{"favorito": true})
		}
	}

	if err := escribirFavoritos(d.user.Fs, append(rutas, peticion.Ruta)); err != nil {
		return http.StatusInternalServerError, err
	}
	return renderJSON(w, r, map[string]bool{"favorito": true})
})

var favoritosDeleteHandler = withUser(func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	objetivo := r.URL.Query().Get("ruta")
	if objetivo == "" {
		return http.StatusBadRequest, fmt.Errorf("falta la ruta")
	}

	quedan := []string{}
	for _, ruta := range leerFavoritos(d.user.Fs) {
		if ruta != objetivo {
			quedan = append(quedan, ruta)
		}
	}
	if err := escribirFavoritos(d.user.Fs, quedan); err != nil {
		return http.StatusInternalServerError, err
	}
	return renderJSON(w, r, map[string]bool{"favorito": false})
})
