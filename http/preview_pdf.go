// Miniaturas de PDF y de archivos .ai para ishadrive-files.
//
// La empresa tiene 5,707 archivos de Illustrator y en la cuadricula todos se
// veian igual: un icono generico. Para encontrar un vector habia que abrirlos
// de uno en uno.
//
// Como los .ai son PDF por dentro (ver files/mime.go), basta con dibujar su
// primera pagina y pasarla por el mismo redimensionado y la misma cache que
// usan las fotos. El resultado es un catalogo de vectores que se puede ojear.
//
// El dibujado lo hace pdftoppm, de poppler, que va en la imagen.
package fbhttp

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/filebrowser/filebrowser/v2/files"
	"github.com/filebrowser/filebrowser/v2/img"
)

const (
	// Un vector complejo puede tardar. Pasado esto, se abandona: mas vale un
	// icono generico que dejar al usuario esperando.
	tiempoMaximoDibujado = 20 * time.Second

	// Techo por si alguien sube un PDF enorme.
	tamanoMaximoPDF = 200 << 20

	// Se acota el lado mayor del dibujo en vez de fijar puntos por pulgada.
	// Con resolucion fija, un plano grande (los vectores de corte llegan a
	// 6803 x 3401 puntos) sale de 10400 x 5200 pixeles: unos 216 MB en
	// memoria al redimensionarlo, y falla. Acotado, cualquier documento
	// ocupa lo mismo, y 1400 basta para la vista previa grande de 1080.
	ladoMaximoDibujado = "1400"
)

func handlePdfPreview(
	w http.ResponseWriter,
	r *http.Request,
	imgSvc ImgService,
	fileCache FileCache,
	file *files.FileInfo,
	previewSize PreviewSize,
	enableThumbnails, resizePreview bool,
) (int, error) {
	if (previewSize == PreviewSizeBig && !resizePreview) ||
		(previewSize == PreviewSizeThumb && !enableThumbnails) {
		return http.StatusNotImplemented, nil
	}

	cacheKey := previewCacheKey(file, previewSize)
	imagen, ok, err := fileCache.Load(r.Context(), cacheKey)
	if err != nil {
		return errToStatus(err), err
	}

	if !ok {
		imagen, err = crearMiniaturaPDF(r.Context(), imgSvc, fileCache, file, previewSize)
		if err != nil {
			log.Printf("miniatura de %s: %v", file.Name, err)
			// Un PDF que no se puede dibujar no es un error del servidor: se
			// responde que no hay miniatura y la interfaz pone su icono.
			return http.StatusNotImplemented, nil
		}
	}

	w.Header().Set("Cache-Control", "private")
	http.ServeContent(w, r, file.Name+".png", file.ModTime, bytes.NewReader(imagen))
	return 0, nil
}

func crearMiniaturaPDF(ctx context.Context, imgSvc ImgService, fileCache FileCache,
	file *files.FileInfo, previewSize PreviewSize) ([]byte, error) {

	png, err := dibujarPrimeraPagina(ctx, file)
	if err != nil {
		return nil, err
	}

	var (
		ancho, alto int
		opciones    []img.Option
	)
	switch previewSize {
	case PreviewSizeBig:
		ancho, alto = 1080, 1080
		opciones = append(opciones,
			img.WithMode(img.ResizeModeFit), img.WithQuality(img.QualityMedium))
	case PreviewSizeThumb:
		ancho, alto = 256, 256
		// Fit y no Fill: recortar un plano de corte por los bordes lo vuelve
		// irreconocible, que es justo lo contrario de lo que se busca.
		opciones = append(opciones,
			img.WithMode(img.ResizeModeFit), img.WithQuality(img.QualityLow),
			img.WithFormat(img.FormatJpeg))
	default:
		return nil, img.ErrUnsupportedFormat
	}

	buf := &bytes.Buffer{}
	if err := imgSvc.Resize(context.Background(), bytes.NewReader(png), ancho, alto, buf, opciones...); err != nil {
		return nil, err
	}

	datos := buf.Bytes()
	go func() {
		if err := fileCache.Store(context.Background(), previewCacheKey(file, previewSize), datos); err != nil {
			fmt.Printf("no se pudo guardar la miniatura en cache: %v\n", err)
		}
	}()

	return datos, nil
}

// dibujarPrimeraPagina saca un PNG de la primera pagina del documento.
//
// pdftoppm necesita un archivo de verdad y el contenido puede venir de
// cualquier sistema de archivos, asi que se vuelca a un temporal.
func dibujarPrimeraPagina(ctx context.Context, file *files.FileInfo) ([]byte, error) {
	carpeta, err := os.MkdirTemp("", "ishadrive-pdf-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(carpeta)

	entrada := filepath.Join(carpeta, "entrada.pdf")
	destino, err := os.Create(entrada)
	if err != nil {
		return nil, err
	}

	origen, err := file.Fs.Open(file.Path)
	if err != nil {
		destino.Close()
		return nil, err
	}
	_, err = io.Copy(destino, io.LimitReader(origen, tamanoMaximoPDF))
	origen.Close()
	if cerrar := destino.Close(); err == nil {
		err = cerrar
	}
	if err != nil {
		return nil, err
	}

	plazo, cancelar := context.WithTimeout(ctx, tiempoMaximoDibujado)
	defer cancelar()

	salida := filepath.Join(carpeta, "salida")
	cmd := exec.CommandContext(plazo, "pdftoppm",
		"-png",
		"-f", "1", "-l", "1", // solo la primera pagina
		"-scale-to", ladoMaximoDibujado,
		"-singlefile",
		entrada, salida,
	)
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("no se pudo dibujar el documento: %w", err)
	}

	return os.ReadFile(salida + ".png")
}
