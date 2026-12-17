package synth

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"time"
)

// rasterDPI son los puntos por pulgada de la imagen de cada página escaneada: como un escáner de
// oficina en calidad normal.
const rasterDPI = 200

// Rasterize convierte un PDF de texto en uno «escaneado»: cada página pasa a una imagen en grises
// (con pdftoppm), se inclina un poco, se le agrega un poco de ruido como el de un escáner y se
// guarda en JPEG. El resultado no tiene texto: solo se puede leer con OCR. seed hace que el ruido
// sea siempre el mismo para el mismo estado de cuenta.
func Rasterize(ctx context.Context, pdf []byte, seed uint64) ([]byte, error) {
	program, err := exec.LookPath("pdftoppm")
	if err != nil {
		return nil, fmt.Errorf("sintéticos: no se encontró pdftoppm; instala Poppler")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	workdir, err := os.MkdirTemp("", "konto-sinteticos-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(workdir)
	input := filepath.Join(workdir, "texto.pdf")
	if err := os.WriteFile(input, pdf, 0o600); err != nil {
		return nil, err
	}
	command := exec.CommandContext(ctx, program, "-r", fmt.Sprint(rasterDPI), "-gray", "-png", input, filepath.Join(workdir, "pagina"))
	if output, err := command.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("sintéticos: pdftoppm falló: %v: %s", err, output)
	}
	names, err := filepath.Glob(filepath.Join(workdir, "pagina-*.png"))
	if err != nil || len(names) == 0 {
		return nil, fmt.Errorf("sintéticos: pdftoppm no generó imágenes")
	}
	sort.Strings(names)
	random := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	var pages []imagePage
	for index, name := range names {
		page, err := scanPage(name, random, index)
		if err != nil {
			return nil, err
		}
		pages = append(pages, page)
	}
	return imagePDF(pages), nil
}

// scanPage lee la imagen de una página, la «escanea» (inclinación y ruido) y la pasa a JPEG.
func scanPage(name string, random *rand.Rand, index int) (imagePage, error) {
	file, err := os.Open(name)
	if err != nil {
		return imagePage{}, err
	}
	defer file.Close()
	decoded, err := png.Decode(file)
	if err != nil {
		return imagePage{}, fmt.Errorf("sintéticos: imagen de la página %d: %w", index+1, err)
	}
	// Una inclinación pequeña, distinta en cada página, como la de una hoja puesta a mano.
	angle := (random.Float64()*0.8 - 0.4) * math.Pi / 180
	scanned := rotateWithNoise(decoded, angle, random)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, scanned, &jpeg.Options{Quality: 80}); err != nil {
		return imagePage{}, err
	}
	bounds := scanned.Bounds()
	return imagePage{width: bounds.Dx(), height: bounds.Dy(), jpeg: out.Bytes()}, nil
}

// rotateWithNoise gira una imagen un ángulo pequeño alrededor de su centro (interpolación
// bilineal, como el suavizado de un escáner; fondo blanco) y le agrega ruido: un leve gris de fondo
// y algún punto suelto.
func rotateWithNoise(source image.Image, angle float64, random *rand.Rand) *image.Gray {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	gray := image.NewGray(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			gray.SetGray(x, y, color.GrayModel.Convert(source.At(x+bounds.Min.X, y+bounds.Min.Y)).(color.Gray))
		}
	}
	// at da el gris de un punto de la imagen original; fuera de ella, blanco.
	at := func(x, y int) float64 {
		if x < 0 || y < 0 || x >= width || y >= height {
			return 255
		}
		return float64(gray.Pix[y*gray.Stride+x])
	}
	result := image.NewGray(image.Rect(0, 0, width, height))
	centerX, centerY := float64(width)/2, float64(height)/2
	sin, cos := math.Sin(angle), math.Cos(angle)
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			dx, dy := float64(x)-centerX, float64(y)-centerY
			sourceX := cos*dx + sin*dy + centerX
			sourceY := -sin*dx + cos*dy + centerY
			left, top := math.Floor(sourceX), math.Floor(sourceY)
			fx, fy := sourceX-left, sourceY-top
			x0, y0 := int(left), int(top)
			value := (at(x0, y0)*(1-fx)+at(x0+1, y0)*fx)*(1-fy) + (at(x0, y0+1)*(1-fx)+at(x0+1, y0+1)*fx)*fy
			// Fondo un poco gris y, muy de vez en cuando, un punto suelto.
			shade := int(math.Round(value)) - random.IntN(12)
			if random.IntN(40000) == 0 {
				shade = random.IntN(120)
			}
			result.SetGray(x, y, color.Gray{Y: uint8(max(0, min(255, shade)))})
		}
	}
	return result
}
