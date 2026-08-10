// Integracion con OnlyOffice para ishadrive-files.
//
// Permite editar documentos y hojas de calculo desde el navegador, sin
// descargarlos. El servidor de documentos (OnlyOffice Document Server) corre
// aparte y se comunica con nosotros por HTTP.
//
// El flujo es:
//
//  1. El navegador pide /api/office/config con su sesion normal. Le devolvemos
//     la configuracion del editor, firmada con el secreto compartido.
//  2. El editor le pide el archivo al servidor de documentos, y este lo
//     descarga de /api/office/file.
//  3. Al guardar, el servidor de documentos avisa a /api/office/callback y nos
//     da una URL temporal desde donde bajar el archivo ya editado.
//
// Los pasos 2 y 3 los hace el servidor de documentos, no el navegador, asi que
// no puede enviar la cabecera X-Auth de una sesion. Por eso esas dos rutas
// llevan su propio token: firmado con la misma llave del servidor, valido para
// UN solo archivo, y con caducidad corta. Asi no se toca la autenticacion
// principal ni se abre una puerta general.
//
// Se configura por variables de entorno:
//
//	FILEBROWSER_ONLYOFFICE_URL       donde el NAVEGADOR ve el servidor de documentos
//	FILEBROWSER_ONLYOFFICE_INTERNAL  donde lo vemos NOSOTROS (opcional)
//	FILEBROWSER_ONLYOFFICE_SECRET    secreto compartido con el servidor
//	FILEBROWSER_ONLYOFFICE_SELF      donde el SERVIDOR DE DOCUMENTOS nos ve a nosotros
package fbhttp

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/spf13/afero"

	"github.com/filebrowser/filebrowser/v2/files"
)

const (
	accionDescarga = "descarga"
	accionGuardado = "guardado"

	// margen amplio: una sesion de edicion puede durar horas
	vidaDelToken = 12 * time.Hour

	limiteDescarga = 512 << 20 // 512 MB
)

// extensiones que sabe editar, y con que editor
var editoresOffice = map[string]string{
	".doc": "word", ".docx": "word", ".docm": "word", ".dot": "word",
	".dotx": "word", ".odt": "word", ".ott": "word", ".rtf": "word",
	".txt": "word", ".fodt": "word", ".epub": "word",

	".xls": "cell", ".xlsx": "cell", ".xlsm": "cell", ".xlt": "cell",
	".xltx": "cell", ".ods": "cell", ".ots": "cell", ".csv": "cell",
	".fods": "cell",

	".ppt": "slide", ".pptx": "slide", ".pps": "slide", ".ppsx": "slide",
	".pot": "slide", ".potx": "slide", ".odp": "slide", ".otp": "slide",
	".fodp": "slide",
}

func officeConfigurado() bool {
	return os.Getenv("FILEBROWSER_ONLYOFFICE_URL") != "" &&
		os.Getenv("FILEBROWSER_ONLYOFFICE_SECRET") != ""
}

func officeSecreto() []byte {
	return []byte(os.Getenv("FILEBROWSER_ONLYOFFICE_SECRET"))
}

// donde el servidor de documentos puede alcanzarnos
func officeNuestraURL(r *http.Request) string {
	if u := os.Getenv("FILEBROWSER_ONLYOFFICE_SELF"); u != "" {
		return strings.TrimRight(u, "/")
	}
	esquema := "http"
	if r.TLS != nil {
		esquema = "https"
	}
	return esquema + "://" + r.Host
}

// EsEditableOffice indica si la extension se puede abrir en el editor.
func EsEditableOffice(nombre string) bool {
	if !officeConfigurado() {
		return false
	}
	_, ok := editoresOffice[strings.ToLower(filepath.Ext(nombre))]
	return ok
}

// --- token propio para el servidor de documentos ----------------------------

type reclamosOffice struct {
	Ruta    string `json:"ruta"`
	Usuario uint   `json:"usuario"`
	Accion  string `json:"accion"`
	jwt.RegisteredClaims
}

func firmarTokenOffice(llave []byte, ruta string, usuario uint, accion string) (string, error) {
	ahora := time.Now()
	t := jwt.NewWithClaims(jwt.SigningMethodHS256, &reclamosOffice{
		Ruta:    ruta,
		Usuario: usuario,
		Accion:  accion,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(ahora),
			ExpiresAt: jwt.NewNumericDate(ahora.Add(vidaDelToken)),
		},
	})
	return t.SignedString(llave)
}

func validarTokenOffice(llave []byte, cadena, accion string) (*reclamosOffice, error) {
	var c reclamosOffice
	_, err := jwt.ParseWithClaims(cadena, &c, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("metodo de firma inesperado")
		}
		return llave, nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil {
		return nil, err
	}
	if c.Accion != accion {
		return nil, fmt.Errorf("el token no sirve para esta accion")
	}
	return &c, nil
}

// --- configuracion que se le entrega al editor ------------------------------

var officeConfigGetHandler = withUser(func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	if !officeConfigurado() {
		return http.StatusNotImplemented, fmt.Errorf("la edicion de documentos no esta configurada")
	}

	ruta := r.URL.Query().Get("path")
	if ruta == "" {
		return http.StatusBadRequest, fmt.Errorf("falta la ruta del archivo")
	}

	archivo, err := files.NewFileInfo(&files.FileOptions{
		Fs:      d.user.Fs,
		Path:    ruta,
		Modify:  d.user.Perm.Modify,
		Expand:  false,
		Checker: d,
	})
	if err != nil {
		return errToStatus(err), err
	}

	tipo, ok := editoresOffice[strings.ToLower(filepath.Ext(archivo.Name))]
	if !ok {
		return http.StatusBadRequest, fmt.Errorf("ese tipo de archivo no se puede editar aqui")
	}

	tokenDescarga, err := firmarTokenOffice(d.settings.Key, ruta, d.user.ID, accionDescarga)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	tokenGuardado, err := firmarTokenOffice(d.settings.Key, ruta, d.user.ID, accionGuardado)
	if err != nil {
		return http.StatusInternalServerError, err
	}

	// La clave identifica esta version del documento. Debe cambiar cuando el
	// archivo cambie, o el servidor de documentos servira una copia vieja de
	// su cache.
	suma := sha256.Sum256([]byte(fmt.Sprintf("%d:%s:%d:%d",
		d.user.ID, ruta, archivo.ModTime.UnixNano(), archivo.Size)))
	clave := hex.EncodeToString(suma[:])[:20]

	nuestra := officeNuestraURL(r)
	modo := "view"
	if d.user.Perm.Modify {
		modo = "edit"
	}

	config := map[string]interface{}{
		"document": map[string]interface{}{
			"fileType": strings.TrimPrefix(strings.ToLower(filepath.Ext(archivo.Name)), "."),
			"key":      clave,
			"title":    archivo.Name,
			"url":      nuestra + "/api/office/file?t=" + tokenDescarga,
			"permissions": map[string]interface{}{
				"edit":     d.user.Perm.Modify,
				"download": d.user.Perm.Download,
				"print":    d.user.Perm.Download,
			},
		},
		"documentType": tipo,
		"editorConfig": map[string]interface{}{
			"callbackUrl": nuestra + "/api/office/callback?t=" + tokenGuardado,
			"lang":        d.user.Locale,
			"mode":        modo,
			"user": map[string]interface{}{
				"id":   fmt.Sprint(d.user.ID),
				"name": d.user.Username,
			},
			"customization": map[string]interface{}{
				"autosave":      true,
				"forcesave":     true,
				"compactHeader": false,
			},
		},
	}

	// El servidor de documentos exige que la configuracion venga firmada.
	firmada := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims(config))
	cadena, err := firmada.SignedString(officeSecreto())
	if err != nil {
		return http.StatusInternalServerError, err
	}
	config["token"] = cadena

	return renderJSON(w, r, map[string]interface{}{
		"config":    config,
		"serverUrl": strings.TrimRight(os.Getenv("FILEBROWSER_ONLYOFFICE_URL"), "/"),
	})
})

// --- entrega del archivo al servidor de documentos --------------------------

var officeFileGetHandler = func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	if !officeConfigurado() {
		return http.StatusNotImplemented, nil
	}

	c, err := validarTokenOffice(d.settings.Key, r.URL.Query().Get("t"), accionDescarga)
	if err != nil {
		return http.StatusUnauthorized, err
	}

	usuario, err := d.store.Users.Get(d.server.Root, d.server.FollowExternalSymlinks, c.Usuario)
	if err != nil {
		return http.StatusUnauthorized, err
	}

	// El verificador de reglas se apoya en el usuario del contexto. Como esta
	// ruta no pasa por la autenticacion normal, hay que colocarlo a mano: sin
	// el, NewFileInfo se cae al llamarlo sin comprobar si existe.
	d.user = usuario

	archivo, err := files.NewFileInfo(&files.FileOptions{
		Fs:      usuario.Fs,
		Path:    c.Ruta,
		Modify:  usuario.Perm.Modify,
		Expand:  false,
		Checker: d,
	})
	if err != nil {
		return errToStatus(err), err
	}

	fd, err := archivo.Fs.Open(archivo.Path)
	if err != nil {
		return http.StatusInternalServerError, err
	}
	defer fd.Close()

	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, archivo.Name, archivo.ModTime, fd)
	return 0, nil
}

// --- aviso de guardado ------------------------------------------------------

type avisoOffice struct {
	Key    string `json:"key"`
	Status int    `json:"status"`
	URL    string `json:"url"`
}

var officeCallbackPostHandler = func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	if !officeConfigurado() {
		return http.StatusNotImplemented, nil
	}

	c, err := validarTokenOffice(d.settings.Key, r.URL.Query().Get("t"), accionGuardado)
	if err != nil {
		return http.StatusUnauthorized, err
	}

	var aviso avisoOffice
	cuerpo, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return http.StatusBadRequest, err
	}
	if err := json.Unmarshal(cuerpo, &aviso); err != nil {
		return http.StatusBadRequest, err
	}

	// Si el aviso viene firmado, comprobamos la firma antes de hacerle caso.
	if err := comprobarFirmaDelAviso(r, cuerpo, &aviso); err != nil {
		return http.StatusUnauthorized, err
	}

	// 2 = listo para guardar, 6 = guardado forzado mientras se sigue editando.
	// El resto son avisos informativos que solo hay que responder.
	if aviso.Status != 2 && aviso.Status != 6 {
		return renderJSON(w, r, map[string]int{"error": 0})
	}
	if aviso.URL == "" {
		return http.StatusBadRequest, fmt.Errorf("el aviso de guardado no trae la direccion del archivo")
	}

	usuario, err := d.store.Users.Get(d.server.Root, d.server.FollowExternalSymlinks, c.Usuario)
	if err != nil {
		return http.StatusUnauthorized, err
	}
	if !usuario.Perm.Modify {
		return http.StatusForbidden, fmt.Errorf("sin permiso para modificar")
	}

	if err := guardarDesdeOffice(usuario.Fs, c.Ruta, aviso.URL, d.settings.FileMode); err != nil {
		return http.StatusInternalServerError, err
	}

	return renderJSON(w, r, map[string]int{"error": 0})
}

func comprobarFirmaDelAviso(r *http.Request, cuerpo []byte, aviso *avisoOffice) error {
	cadena := ""
	if cab := r.Header.Get("Authorization"); strings.HasPrefix(cab, "Bearer ") {
		cadena = strings.TrimPrefix(cab, "Bearer ")
	}
	if cadena == "" {
		var conToken struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(cuerpo, &conToken)
		cadena = conToken.Token
	}
	if cadena == "" {
		// El servidor de documentos puede estar configurado sin firma.
		return nil
	}

	var reclamos jwt.MapClaims
	_, err := jwt.ParseWithClaims(cadena, &reclamos, func(t *jwt.Token) (interface{}, error) {
		return officeSecreto(), nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil {
		return fmt.Errorf("la firma del aviso no es valida: %w", err)
	}

	// Dentro del token viene el aviso autentico: es el que vale.
	if dentro, ok := reclamos["payload"].(map[string]interface{}); ok {
		reclamos = dentro
	}
	if v, ok := reclamos["status"].(float64); ok {
		aviso.Status = int(v)
	}
	if v, ok := reclamos["url"].(string); ok && v != "" {
		aviso.URL = v
	}
	return nil
}

// reescribirServidor cambia el servidor de una direccion por el interno,
// conservando ruta y parametros.
//
// Al guardar, el editor nos pasa una direccion construida con el nombre por el
// que a el lo alcanzaron: puede ser localhost, la IP de la red local o el
// nombre publico, y cambia segun como se abriera la sesion. Antes se sustituia
// texto buscando el valor de ONLYOFFICE_URL; cuando no coincidia -bastaba con
// que la sesion fuera anterior a un cambio de configuracion- no se traducia
// nada, se intentaba descargar del propio contenedor y el guardado se perdia.
//
// Reescribir el servidor entero es indiferente a como nos hablen.
func reescribirServidor(direccion string) string {
	interno := os.Getenv("FILEBROWSER_ONLYOFFICE_INTERNAL")
	if interno == "" {
		return direccion
	}

	destino, err := url.Parse(strings.TrimRight(interno, "/"))
	if err != nil || destino.Host == "" {
		return direccion
	}

	original, err := url.Parse(direccion)
	if err != nil || original.Host == "" {
		return direccion
	}

	original.Scheme = destino.Scheme
	original.Host = destino.Host
	return original.String()
}

// guardarDesdeOffice baja el archivo ya editado y reemplaza el original.
// Escribe primero en un temporal y luego renombra, para que un corte a media
// descarga no deje el documento a medias.
func guardarDesdeOffice(fs afero.Fs, ruta, origen string, modo os.FileMode) error {
	origen = reescribirServidor(origen)

	cliente := &http.Client{Timeout: 5 * time.Minute}
	resp, err := cliente.Get(origen)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("el servidor de documentos respondio %d", resp.StatusCode)
	}

	temporal := filepath.Join(filepath.Dir(ruta),
		"."+filepath.Base(ruta)+".guardando")

	fd, err := fs.OpenFile(temporal, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, modo)
	if err != nil {
		return err
	}
	_, err = io.Copy(fd, io.LimitReader(resp.Body, limiteDescarga))
	cerrar := fd.Close()
	if err == nil {
		err = cerrar
	}
	if err != nil {
		_ = fs.Remove(temporal)
		return err
	}

	// ishadrive-files: el documento tal y como estaba se archiva justo
	// antes de que el editado ocupe su sitio.
	_ = guardarVersion(fs, ruta)

	if err := fs.Rename(temporal, ruta); err != nil {
		_ = fs.Remove(temporal)
		return err
	}
	return nil
}

// --- guardado a peticion del usuario ----------------------------------------
//
// OnlyOffice guarda solo, unos segundos despues del ultimo cambio. Pero la
// gente espera un boton de guardar, asi que le pedimos al servidor de
// documentos que descargue lo editado ahora mismo. El resto del camino es el
// mismo: nos avisa por /api/office/callback y de ahi lo escribimos.

type ordenOffice struct {
	C   string `json:"c"`
	Key string `json:"key"`
}

var officeSavePostHandler = withUser(func(w http.ResponseWriter, r *http.Request, d *data) (int, error) {
	if !officeConfigurado() {
		return http.StatusNotImplemented, nil
	}

	var peticion struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&peticion); err != nil {
		return http.StatusBadRequest, err
	}
	if peticion.Key == "" {
		return http.StatusBadRequest, fmt.Errorf("falta la clave del documento")
	}

	servidor := os.Getenv("FILEBROWSER_ONLYOFFICE_INTERNAL")
	if servidor == "" {
		servidor = os.Getenv("FILEBROWSER_ONLYOFFICE_URL")
	}
	servidor = strings.TrimRight(servidor, "/")

	orden := ordenOffice{C: "forcesave", Key: peticion.Key}
	cuerpo, err := json.Marshal(orden)
	if err != nil {
		return http.StatusInternalServerError, err
	}

	firmada := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"c":   orden.C,
		"key": orden.Key,
	})
	token, err := firmada.SignedString(officeSecreto())
	if err != nil {
		return http.StatusInternalServerError, err
	}

	req, err := http.NewRequest("POST",
		servidor+"/coauthoring/CommandService.ashx", strings.NewReader(string(cuerpo)))
	if err != nil {
		return http.StatusInternalServerError, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	cliente := &http.Client{Timeout: 30 * time.Second}
	resp, err := cliente.Do(req)
	if err != nil {
		return http.StatusBadGateway, err
	}
	defer resp.Body.Close()

	var respuesta struct {
		Error int `json:"error"`
	}
	crudo, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = json.Unmarshal(crudo, &respuesta)

	// 0 = se pidio el guardado. 4 = no habia cambios que guardar, que para el
	// usuario tambien es exito: su documento ya esta al dia.
	if respuesta.Error != 0 && respuesta.Error != 4 {
		return http.StatusBadGateway,
			fmt.Errorf("el servidor de documentos respondio con error %d", respuesta.Error)
	}

	return renderJSON(w, r, map[string]interface{}{
		"guardado":   true,
		"sinCambios": respuesta.Error == 4,
	})
})
