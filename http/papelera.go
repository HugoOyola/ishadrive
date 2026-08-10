// Papelera para ishadrive-files.
//
// El proyecto original borra de forma definitiva. Como el equipo viene de
// Nextcloud, donde equivocarse tenia arreglo, aqui lo que se borra se mueve a
// una carpeta oculta dentro del espacio de cada usuario y se puede recuperar
// durante un tiempo.
//
// Cada elemento borrado deja dos archivos en .papelera:
//
//	1754300000_presupuesto.xlsx          el archivo o carpeta tal cual
//	1754300000_presupuesto.xlsx.origen   una linea con su ruta original
//
// Se guarda asi, y no en un indice unico, para que dos borrados a la vez no
// puedan pisarse, y para que todo siga siendo legible si algun dia hay que
// rescatar algo a mano desde el disco.
package fbhttp

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/afero"
)

const (
	carpetaPapelera = "/.papelera"
	sufijoOrigen    = ".origen"
	diasEnPapelera  = 30
)

type elementoPapelera struct {
	ID       string    `json:"id"`
	Nombre   string    `json:"nombre"`
	Origen   string    `json:"origen"`
	Borrado  time.Time `json:"borrado"`
	Tamano   int64     `json:"tamano"`
	EsDir    bool      `json:"esDirectorio"`
	DiasVida int       `json:"diasRestantes"`
}

// moverOCopiar mueve una ruta y, si el sistema no lo permite, copia y borra.
//
// Renombrar solo funciona dentro de un mismo montaje. Desde que las carpetas
// compartidas se montan dentro del espacio de cada persona, borrar algo ahi
// dentro significa sacarlo de su montaje, y el movimiento falla aunque todo
// este en el mismo disco. Sin esto, quien trabajara en una carpeta compartida
// no podria borrar nada.
func moverOCopiar(fs afero.Fs, origen, destino string) error {
	if err := fs.Rename(origen, destino); err == nil {
		return nil
	}
	if err := copiarArbol(fs, origen, destino); err != nil {
		return err
	}
	return fs.RemoveAll(origen)
}

// copiarArbol duplica un archivo o una carpeta entera.
func copiarArbol(fs afero.Fs, origen, destino string) error {
	info, err := fs.Stat(origen)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return copiarArchivo(fs, origen, destino)
	}
	if err := fs.MkdirAll(destino, 0o755); err != nil {
		return err
	}
	hijos, err := afero.ReadDir(fs, origen)
	if err != nil {
		return err
	}
	for _, h := range hijos {
		if err := copiarArbol(fs, path.Join(origen, h.Name()), path.Join(destino, h.Name())); err != nil {
			return err
		}
	}
	return nil
}

// papeleraActiva dice si el borrado debe pasar por la papelera.
//
// Se puede apagar por instancia con FILEBROWSER_PAPELERA=off. Hace falta
// cuando el alcance de un usuario abarca varios discos: la papelera vive en
// la raiz de ese alcance, y borrar algo de otro disco obligaria a copiarlo
// alli primero. En la biblioteca de peliculas eso significaria copiar decenas
// de gigas al disco del sistema cada vez que alguien borra una serie.
func papeleraActiva() bool {
	return !strings.EqualFold(os.Getenv("FILEBROWSER_PAPELERA"), "off")
}

// moverAPapelera aparta el archivo en vez de eliminarlo.
func moverAPapelera(fs afero.Fs, ruta string) error {
	if err := fs.MkdirAll(carpetaPapelera, 0o755); err != nil {
		return err
	}

	nombre := path.Base(ruta)
	id := fmt.Sprintf("%d_%s", time.Now().UnixNano()/int64(time.Millisecond), nombre)
	destino := path.Join(carpetaPapelera, id)

	// Si por lo que sea ya existe, se le anade un contador.
	for i := 1; ; i++ {
		if _, err := fs.Stat(destino); os.IsNotExist(err) {
			break
		}
		id = fmt.Sprintf("%d_%d_%s", time.Now().UnixNano()/int64(time.Millisecond), i, nombre)
		destino = path.Join(carpetaPapelera, id)
	}

	if err := moverOCopiar(fs, ruta, destino); err != nil {
		return err
	}

	// La nota con la ruta original. Si falla, el archivo ya esta a salvo: se
	// podra recuperar a mano aunque no automaticamente.
	fd, err := fs.OpenFile(destino+sufijoOrigen, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err == nil {
		_, _ = fd.WriteString(ruta)
		_ = fd.Close()
	}
	return nil
}

// purgarPapelera elimina definitivamente lo que lleve demasiado tiempo dentro.
func purgarPapelera(fs afero.Fs) {
	entradas, err := afero.ReadDir(fs, carpetaPapelera)
	if err != nil {
		return
	}
	limite := time.Now().AddDate(0, 0, -diasEnPapelera)
	for _, e := range entradas {
		if strings.HasSuffix(e.Name(), sufijoOrigen) {
			continue
		}
		if fechaDeID(e.Name()).Before(limite) {
			ruta := path.Join(carpetaPapelera, e.Name())
			_ = fs.RemoveAll(ruta)
			_ = fs.Remove(ruta + sufijoOrigen)
		}
	}
}

func fechaDeID(id string) time.Time {
	partes := strings.SplitN(id, "_", 2)
	ms, err := strconv.ParseInt(partes[0], 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}

func leerOrigen(fs afero.Fs, id string) string {
	fd, err := fs.Open(path.Join(carpetaPapelera, id+sufijoOrigen))
	if err != nil {
		return ""
	}
	defer fd.Close()
	datos, err := io.ReadAll(io.LimitReader(fd, 4096))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(datos))
}

// --- listado -----------------------------------------------------------------

var papeleraGetHandler = withUser(func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	purgarPapelera(d.user.Fs)

	entradas, err := afero.ReadDir(d.user.Fs, carpetaPapelera)
	if err != nil {
		// Todavia no se ha borrado nada: papelera vacia, no es un error.
		return renderJSON(w, r, []elementoPapelera{})
	}

	lista := []elementoPapelera{}
	for _, e := range entradas {
		if strings.HasSuffix(e.Name(), sufijoOrigen) {
			continue
		}
		borrado := fechaDeID(e.Name())
		origen := leerOrigen(d.user.Fs, e.Name())
		nombre := e.Name()
		if i := strings.Index(nombre, "_"); i >= 0 {
			nombre = nombre[i+1:]
		}
		restantes := diasEnPapelera - int(time.Since(borrado).Hours()/24)
		if restantes < 0 {
			restantes = 0
		}
		lista = append(lista, elementoPapelera{
			ID:       e.Name(),
			Nombre:   nombre,
			Origen:   origen,
			Borrado:  borrado,
			Tamano:   e.Size(),
			EsDir:    e.IsDir(),
			DiasVida: restantes,
		})
	}

	// lo mas reciente primero, que es lo que se suele buscar
	sort.Slice(lista, func(i, j int) bool {
		return lista[i].Borrado.After(lista[j].Borrado)
	})

	return renderJSON(w, r, lista)
})

// --- restaurar ---------------------------------------------------------------

var papeleraRestaurarHandler = withUser(func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	// ishadrive-files: restaurar puede devolver una carpeta entera; el
	// indice del buscador se rehace solo, en segundo plano.
	defer caducarIndice(d.user.Scope)

	if !d.user.Perm.Create {
		return http.StatusForbidden, nil
	}

	var peticion struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&peticion); err != nil {
		return http.StatusBadRequest, err
	}
	if peticion.ID == "" || strings.Contains(peticion.ID, "/") {
		return http.StatusBadRequest, fmt.Errorf("identificador no valido")
	}

	origen := path.Join(carpetaPapelera, peticion.ID)
	if _, err := d.user.Fs.Stat(origen); err != nil {
		return http.StatusNotFound, err
	}

	destino := leerOrigen(d.user.Fs, peticion.ID)
	if destino == "" {
		// Sin la nota, se devuelve a la raiz con su nombre.
		nombre := peticion.ID
		if i := strings.Index(nombre, "_"); i >= 0 {
			nombre = nombre[i+1:]
		}
		destino = "/" + nombre
	}

	if !d.Check(destino) {
		return http.StatusForbidden, nil
	}

	// Si mientras tanto crearon algo con el mismo nombre, no se pisa.
	if _, err := d.user.Fs.Stat(destino); err == nil {
		destino = addVersionSuffix(destino, d.user.Fs)
	}

	if err := d.user.Fs.MkdirAll(path.Dir(destino), 0o755); err != nil {
		return http.StatusInternalServerError, err
	}
	if err := moverOCopiar(d.user.Fs, origen, destino); err != nil {
		return http.StatusInternalServerError, err
	}
	_ = d.user.Fs.Remove(origen + sufijoOrigen)

	return renderJSON(w, r, map[string]string{"restaurado": destino})
})

// --- borrado definitivo ------------------------------------------------------

var papeleraDeleteHandler = withUser(func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	if !d.user.Perm.Delete {
		return http.StatusForbidden, nil
	}

	id := r.URL.Query().Get("id")

	// Sin identificador se vacia entera.
	if id == "" {
		if err := d.user.Fs.RemoveAll(carpetaPapelera); err != nil {
			return http.StatusInternalServerError, err
		}
		return http.StatusNoContent, nil
	}

	if strings.Contains(id, "/") {
		return http.StatusBadRequest, fmt.Errorf("identificador no valido")
	}
	ruta := path.Join(carpetaPapelera, id)
	if err := d.user.Fs.RemoveAll(ruta); err != nil {
		return http.StatusInternalServerError, err
	}
	_ = d.user.Fs.Remove(ruta + sufijoOrigen)

	return http.StatusNoContent, nil
})
