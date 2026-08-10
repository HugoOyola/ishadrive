// Buscador con indice para ishadrive-files.
//
// El buscador del proyecto original recorre el disco entero en cada consulta.
// Medido contra la biblioteca real -158,311 archivos- eso son 3.2 segundos con
// la cache caliente, y bastante mas en frio. Con eso no se puede escribir y ver
// resultados a la vez, que es lo que hace que buscar en Drive se sienta
// inmediato.
//
// Aqui se recorre el disco una vez, se guarda en memoria la lista de rutas, y
// las consultas se responden contra esa lista. El indice se rehace solo cuando
// caduca, y en segundo plano: mientras tanto se sigue respondiendo con el que
// habia, porque una respuesta de hace un minuto es infinitamente mejor que
// tres segundos de espera.
//
// Tambien se marca como caducado en cuanto alguien sube, borra o mueve algo,
// para que lo que acabas de guardar aparezca al buscarlo.
package fbhttp

import (
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/afero"
)

const (
	// Cada cuanto se rehace el indice por su cuenta. Las modificaciones que
	// pasan por la aplicacion lo caducan al momento; esto es la red de
	// seguridad para lo que entra por otras vias, como Samba.
	vidaIndice = 5 * time.Minute

	// Tope de resultados. Nadie mira mas alla de la primera pantalla, y cada
	// resultado cuesta una consulta al disco para saber su tamano y su fecha.
	resultadosMaximos = 200
)

type entradaIndice struct {
	ruta   string
	nombre string // en minusculas, para comparar sin convertir cada vez
	esDir  bool
	fecha  time.Time
}

type indiceScope struct {
	mu         sync.RWMutex
	entradas   []entradaIndice
	construido time.Time
	generando  bool
}

var (
	indicesMu sync.Mutex
	indices   = map[string]*indiceScope{}
)

// obtenerIndice devuelve el indice de un espacio, construyendolo si es la
// primera vez. Si esta caducado lanza la reconstruccion en segundo plano y
// devuelve el que hay: esperar tres segundos por estar al dia no compensa.
func obtenerIndice(scope string, fs afero.Fs) *indiceScope {
	indicesMu.Lock()
	idx, ok := indices[scope]
	if !ok {
		idx = &indiceScope{}
		indices[scope] = idx
	}
	indicesMu.Unlock()

	idx.mu.RLock()
	vacio := idx.construido.IsZero()
	caducado := time.Since(idx.construido) > vidaIndice
	generando := idx.generando
	idx.mu.RUnlock()

	if vacio {
		idx.reconstruir(fs)
		return idx
	}

	if caducado && !generando {
		idx.mu.Lock()
		idx.generando = true
		idx.mu.Unlock()
		go func() {
			idx.reconstruir(fs)
			idx.mu.Lock()
			idx.generando = false
			idx.mu.Unlock()
		}()
	}

	return idx
}

// caducarIndice marca el indice como viejo para que se rehaga entero.
//
// Se le pone una fecha vieja y no cero a proposito: cero significa "no hay
// indice" y obliga a esperar la reconstruccion. Con una fecha vieja se rehace
// en segundo plano y mientras tanto se sigue respondiendo. Es para los cambios
// que no se pueden seguir de uno en uno, como restaurar de la papelera.
func caducarIndice(scope string) {
	indicesMu.Lock()
	defer indicesMu.Unlock()
	if idx, ok := indices[scope]; ok {
		idx.mu.Lock()
		if !idx.construido.IsZero() {
			idx.construido = time.Now().Add(-2 * vidaIndice)
		}
		idx.mu.Unlock()
	}
}

// refrescarEnIndice pone al dia unas rutas concretas sin tocar el resto.
//
// Rehacer el indice entero cuesta 3.5 segundos con 150,000 archivos. Si cada
// subida lo tirara, con el equipo trabajando casi ninguna busqueda llegaria a
// aprovecharlo, que era justo el problema que veniamos a resolver. Aqui se
// quita la entrada vieja y se mete la nueva, y se acabo.
//
// Sirve para las cuatro cosas que pueden pasarle a una ruta: aparecer,
// cambiar, desaparecer y mudarse. Basta con mirar si sigue existiendo.
func refrescarEnIndice(scope string, fs afero.Fs, rutas ...string) {
	indicesMu.Lock()
	idx, ok := indices[scope]
	indicesMu.Unlock()
	if !ok {
		return
	}

	idx.mu.Lock()
	defer idx.mu.Unlock()

	// Si todavia no hay indice no hay nada que poner al dia: se construira
	// entero en la primera busqueda, ya con estos cambios dentro.
	if idx.construido.IsZero() {
		return
	}

	for _, ruta := range rutas {
		if ruta == "" || ruta == "/" {
			continue
		}
		ruta = path.Clean(ruta)

		// Fuera la entrada y todo lo que colgaba de ella: al mover o borrar
		// una carpeta se van tambien sus hijos.
		prefijo := ruta + "/"
		quedan := idx.entradas[:0]
		for _, e := range idx.entradas {
			if e.ruta == ruta || strings.HasPrefix(e.ruta, prefijo) {
				continue
			}
			quedan = append(quedan, e)
		}
		idx.entradas = quedan

		info, err := fs.Stat(ruta)
		if err != nil {
			// Ya no existe: se borro o se movio a otro sitio.
			continue
		}
		if strings.HasPrefix(info.Name(), ".") {
			continue
		}

		idx.entradas = append(idx.entradas, entradaIndice{
			ruta:   ruta,
			nombre: strings.ToLower(info.Name()),
			esDir:  info.IsDir(),
			fecha:  info.ModTime(),
		})

		// Si es una carpeta, lo que trae dentro tambien entra.
		if info.IsDir() {
			_ = afero.Walk(fs, ruta, func(hijo string, hi os.FileInfo, err error) error {
				if err != nil || hi == nil || hijo == ruta {
					return nil
				}
				nombre := hi.Name()
				if strings.HasPrefix(nombre, ".") {
					if hi.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				idx.entradas = append(idx.entradas, entradaIndice{
					ruta:   hijo,
					nombre: strings.ToLower(nombre),
					esDir:  hi.IsDir(),
					fecha:  hi.ModTime(),
				})
				return nil
			})
		}
	}
}

func (i *indiceScope) reconstruir(fs afero.Fs) {
	entradas := make([]entradaIndice, 0, 4096)

	_ = afero.Walk(fs, "/", func(ruta string, info os.FileInfo, err error) error {
		if err != nil || info == nil {
			return nil
		}
		nombre := info.Name()

		if info.IsDir() {
			// Lo interno de ishadrive-files no se busca.
			if ruta != "/" && strings.HasPrefix(nombre, ".") {
				return filepath.SkipDir
			}
			if ruta == "/" {
				return nil
			}
		} else if strings.HasPrefix(nombre, ".") {
			return nil
		}

		entradas = append(entradas, entradaIndice{
			ruta:   ruta,
			nombre: strings.ToLower(nombre),
			esDir:  info.IsDir(),
			fecha:  info.ModTime(),
		})
		return nil
	})

	i.mu.Lock()
	i.entradas = entradas
	i.construido = time.Now()
	i.mu.Unlock()
}

// --- categorias --------------------------------------------------------------

// Agrupa extensiones como las agrupa Drive, en lo que la gente reconoce, no en
// lo que dice el tipo MIME.
var categorias = map[string][]string{
	"documento":   {"doc", "docx", "odt", "rtf", "txt", "md"},
	"hoja":        {"xls", "xlsx", "ods", "csv"},
	"diapositiva": {"ppt", "pptx", "odp"},
	"pdf":         {"pdf"},
	"vector":      {"ai", "eps", "svg", "cdr", "dxf", "dwg"},
	"imagen":      {"jpg", "jpeg", "png", "gif", "bmp", "webp", "tif", "tiff", "heic", "psd"},
	"video":       {"mp4", "mov", "mkv", "avi", "wmv", "flv", "webm", "m4v", "mpg", "mpeg"},
	"audio":       {"mp3", "wav", "flac", "aac", "ogg", "m4a"},
	"comprimido":  {"zip", "rar", "7z", "tar", "gz"},
}

var extensionACategoria = func() map[string]string {
	m := map[string]string{}
	for cat, exts := range categorias {
		for _, e := range exts {
			m[e] = cat
		}
	}
	return m
}()

func categoriaDe(nombre string, esDir bool) string {
	if esDir {
		return "carpeta"
	}
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(nombre)), ".")
	if c, ok := extensionACategoria[ext]; ok {
		return c
	}
	return "otro"
}

// desdeCuando traduce las opciones del desplegable a una fecha.
func desdeCuando(valor string) time.Time {
	ahora := time.Now()
	switch valor {
	case "hoy":
		return ahora.AddDate(0, 0, -1)
	case "semana":
		return ahora.AddDate(0, 0, -7)
	case "mes":
		return ahora.AddDate(0, -1, 0)
	case "ano":
		return ahora.AddDate(-1, 0, 0)
	}
	return time.Time{}
}

// --- consulta ----------------------------------------------------------------

// buscar devuelve las rutas que encajan.
//
// Se exige que aparezcan todas las palabras, en cualquier orden: quien escribe
// "ine daniela" espera el archivo que lleve las dos cosas, no todo lo que
// contenga "ine".
func (i *indiceScope) buscar(consulta, tipo, cuando string, permitido func(string) bool) []string {
	palabras := strings.Fields(strings.ToLower(consulta))
	limite := desdeCuando(cuando)

	i.mu.RLock()
	defer i.mu.RUnlock()

	type resultado struct {
		ruta    string
		empieza bool
		fecha   time.Time
	}
	encontrados := []resultado{}

	for _, e := range i.entradas {
		if !limite.IsZero() && e.fecha.Before(limite) {
			continue
		}
		if tipo != "" && tipo != "todos" && categoriaDe(e.nombre, e.esDir) != tipo {
			continue
		}

		encaja := true
		for _, p := range palabras {
			if !strings.Contains(e.nombre, p) {
				encaja = false
				break
			}
		}
		if !encaja {
			continue
		}
		if permitido != nil && !permitido(e.ruta) {
			continue
		}

		encontrados = append(encontrados, resultado{
			ruta:    e.ruta,
			empieza: len(palabras) > 0 && strings.HasPrefix(e.nombre, palabras[0]),
			fecha:   e.fecha,
		})
	}

	// Lo que empieza por lo que escribiste va primero; despues, lo mas
	// reciente. Es el orden que hace que el archivo que buscas suela estar
	// entre los tres primeros.
	sort.Slice(encontrados, func(a, b int) bool {
		if encontrados[a].empieza != encontrados[b].empieza {
			return encontrados[a].empieza
		}
		return encontrados[a].fecha.After(encontrados[b].fecha)
	})

	if len(encontrados) > resultadosMaximos {
		encontrados = encontrados[:resultadosMaximos]
	}

	rutas := make([]string, 0, len(encontrados))
	for _, r := range encontrados {
		rutas = append(rutas, r.ruta)
	}
	return rutas
}

// --- ruta --------------------------------------------------------------------

var buscarGetHandler = withUser(func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	consulta := strings.TrimSpace(r.URL.Query().Get("q"))
	tipo := r.URL.Query().Get("tipo")
	cuando := r.URL.Query().Get("cuando")

	// Sin texto y sin filtros no hay nada que responder. Con filtros pero sin
	// texto si: "todos los PDF de esta semana" es una busqueda legitima.
	if consulta == "" && (tipo == "" || tipo == "todos") && cuando == "" {
		return renderJSON(w, r, construirListado(d, []string{}, "Resultados"))
	}

	idx := obtenerIndice(d.user.Scope, d.user.Fs)
	rutas := idx.buscar(consulta, tipo, cuando, d.Check)

	return renderJSON(w, r, construirListado(d, rutas, "Resultados"))
})

// estadoIndiceGetHandler sirve para saber si el indice ya esta listo y con
// cuantos archivos, sin tener que mirar los registros del servidor.
var estadoIndiceGetHandler = withUser(func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	idx := obtenerIndice(d.user.Scope, d.user.Fs)

	idx.mu.RLock()
	total := len(idx.entradas)
	construido := idx.construido
	idx.mu.RUnlock()

	return renderJSON(w, r, map[string]string{
		"archivos":   strconv.Itoa(total),
		"construido": construido.Format(time.RFC3339),
	})
})
