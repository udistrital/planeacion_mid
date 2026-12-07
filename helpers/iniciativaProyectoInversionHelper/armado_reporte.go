package iniciativaProyectoInversionHelper

import (
	"fmt"
	"html"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Datos del reporte de una iniciativa aprobada: lo que recorre la plantilla del PDF (docs/Plantilla
// PDF - Iniciativas para proyectos de inversión.html). Son genéricos: módulos, submódulos y bloques (un texto, pares
// etiqueta-valor o una tabla), armados con la plantilla de construcción de la iniciativa, así que la
// plantilla del PDF no nombra submódulos ni campos. Los valores van como texto listo para mostrar:
// cifras en español, catálogos como en el formulario («código - nombre», o solo el nombre si el código
// es interno), casillas como Sí o No y vacioReporte en lo que no se diligenció. Ningún id se muestra.

// vacioReporte es lo que se muestra en lo que no se diligenció.
const vacioReporte = "—"

// claveCual es el campo «¿Cuál?» de las filas que no son de un elemento del catálogo en un espejo de
// catálogo (la otra fuente, el otro resultado): su texto nombra la fila, así que no va como columna.
const claveCual = "cual"

// nivelMaximoReporte es el último nivel con estilo en la plantilla del PDF (3: tabla dentro de un
// elemento de una lista).
const nivelMaximoReporte = 3

type datosReporte struct {
	Iniciativa portadaReporte  `json:"iniciativa"`
	Modulos    []moduloReporte `json:"modulos"`
}

// portadaReporte: Responsable es el nombre de quien creó la iniciativa, el que se guardó al crearla
// (vacioReporte si no se obtuvo).
type portadaReporte struct {
	Nombre      string `json:"nombre"`
	Fecha       string `json:"fecha"`
	Responsable string `json:"responsable"`
}

type moduloReporte struct {
	Nombre     string             `json:"nombre"`
	Submodulos []submoduloReporte `json:"submodulos"`
}

// submoduloReporte: Nombre va vacío si es el mismo del módulo (Anexos), y entonces no lleva título.
type submoduloReporte struct {
	Nombre  string          `json:"nombre"`
	Bloques []bloqueReporte `json:"bloques"`
}

// bloqueReporte es un título (Titulo) con, si trae contenido, uno de estos: Texto, Campos o una tabla
// (Columnas, Filas y, opcional, Pie). Nivel 1 es lo que va directo en el submódulo, 2 cada elemento de
// una lista y 3 una tabla dentro de un elemento. Los vacíos se omiten: en algunos motores de plantillas
// una lista vacía cuenta como verdadera.
type bloqueReporte struct {
	Titulo      string           `json:"titulo,omitempty"`
	Nivel       int              `json:"nivel"`
	Texto       string           `json:"texto,omitempty"`
	Campos      []campoReporte   `json:"campos,omitempty"`
	Columnas    []columnaReporte `json:"columnas,omitempty"`
	NumColumnas int              `json:"num_columnas,omitempty"`
	Filas       []filaReporte    `json:"filas,omitempty"`
	Pie         []celdaReporte   `json:"pie,omitempty"`
	Compacta    bool             `json:"compacta,omitempty"`
}

type campoReporte struct {
	Etiqueta string `json:"etiqueta"`
	Valor    string `json:"valor"`
}

// columnaReporte: Numero alinea la columna a la derecha (cifras).
type columnaReporte struct {
	Nombre string `json:"nombre"`
	Numero bool   `json:"numero,omitempty"`
}

// filaReporte es una fila de celdas o, con Seccion, una fila de título.
type filaReporte struct {
	Celdas  []celdaReporte `json:"celdas,omitempty"`
	Seccion string         `json:"seccion,omitempty"`
}

// celdaReporte: Codigo evita que un código (1-100-I013) se parta en dos líneas.
type celdaReporte struct {
	Valor  string `json:"valor"`
	Numero bool   `json:"numero,omitempty"`
	Codigo bool   `json:"codigo,omitempty"`
}

// armarReporte arma los datos del reporte con lo diligenciado en la iniciativa. Falla si un catálogo no
// se pudo consultar, para no dejar en el PDF códigos en lugar de nombres; un catálogo que ya no existe
// o un código que ya no está en su catálogo se muestran con el código (o vacioReporte, si es interno).
func armarReporte(ctx *contextoIniciativa, catalogos ProveedorCatalogos) (*datosReporte, error) {
	a := &armadorReporte{datos: ctx.datosIniciativa(), catalogos: catalogos, rutas: map[string]*Nodo{}}
	a.indexar(ctx.definicion.Submodulos(), "")
	reporte := &datosReporte{
		Iniciativa: portadaReporte{Nombre: ctx.plan.Nombre, Fecha: fechaReporte(ctx.submodulos), Responsable: responsableReporte(ctx.plan)},
		Modulos:    []moduloReporte{},
	}
	for _, modulo := range ctx.definicion.Modulos {
		armado := moduloReporte{Nombre: modulo.Nombre, Submodulos: []submoduloReporte{}}
		for _, submodulo := range modulo.Hijos {
			armado.Submodulos = append(armado.Submodulos, a.submodulo(modulo, submodulo))
		}
		reporte.Modulos = append(reporte.Modulos, armado)
	}
	if a.err != nil {
		return nil, a.err
	}
	return reporte, nil
}

// escaparReporte escapa para HTML todos los textos del reporte. plantillas_mid inserta los valores en
// la plantilla tal cual, sin escaparlos: sin esto, un «<» o un «&» diligenciado se leería como HTML
// (y una etiqueta escrita en un campo quedaría como parte del PDF).
func escaparReporte(datos *datosReporte) {
	e := html.EscapeString
	portada := &datos.Iniciativa
	portada.Nombre, portada.Fecha, portada.Responsable = e(portada.Nombre), e(portada.Fecha), e(portada.Responsable)
	for i := range datos.Modulos {
		modulo := &datos.Modulos[i]
		modulo.Nombre = e(modulo.Nombre)
		for j := range modulo.Submodulos {
			submodulo := &modulo.Submodulos[j]
			submodulo.Nombre = e(submodulo.Nombre)
			for k := range submodulo.Bloques {
				escaparBloque(&submodulo.Bloques[k])
			}
		}
	}
}

func escaparBloque(bloque *bloqueReporte) {
	e := html.EscapeString
	bloque.Titulo, bloque.Texto = e(bloque.Titulo), e(bloque.Texto)
	for i := range bloque.Campos {
		bloque.Campos[i].Etiqueta, bloque.Campos[i].Valor = e(bloque.Campos[i].Etiqueta), e(bloque.Campos[i].Valor)
	}
	for i := range bloque.Columnas {
		bloque.Columnas[i].Nombre = e(bloque.Columnas[i].Nombre)
	}
	for i := range bloque.Filas {
		bloque.Filas[i].Seccion = e(bloque.Filas[i].Seccion)
		for j := range bloque.Filas[i].Celdas {
			bloque.Filas[i].Celdas[j].Valor = e(bloque.Filas[i].Celdas[j].Valor)
		}
	}
	for i := range bloque.Pie {
		bloque.Pie[i].Valor = e(bloque.Pie[i].Valor)
	}
}

type armadorReporte struct {
	datos     map[string]Datos
	catalogos ProveedorCatalogos
	// rutas son los nodos de la plantilla por su ruta ("objetivos.objetivos_especificos"), para
	// resolver espejos, referencias y calculados que traen datos de otro grupo.
	rutas map[string]*Nodo
	// err es el primer catálogo que no se pudo consultar.
	err error
}

func (a *armadorReporte) indexar(nodos []*Nodo, ruta string) {
	for _, nodo := range nodos {
		propia := rutaCampo(ruta, nodo.Clave())
		a.rutas[propia] = nodo
		a.indexar(nodo.Hijos, propia)
	}
}

// submodulo arma los bloques de un submódulo. Un título igual al del submódulo no se repite (Fuentes de
// financiación, Anexos).
func (a *armadorReporte) submodulo(modulo, submodulo *Nodo) submoduloReporte {
	armado := submoduloReporte{Nombre: submodulo.Nombre, Bloques: []bloqueReporte{}}
	if submodulo.Nombre == modulo.Nombre {
		armado.Nombre = ""
	}
	for _, bloque := range a.bloquesDe(submodulo.Hijos, a.datos[submodulo.Clave()], alcanceReporte{}, 1, "") {
		if bloque.Titulo == submodulo.Nombre {
			bloque.Titulo = ""
		}
		if bloque.Titulo != "" || bloque.Texto != "" || len(bloque.Campos) > 0 || len(bloque.Columnas) > 0 {
			armado.Bloques = append(armado.Bloques, bloque)
		}
	}
	return armado
}

// alcanceReporte es el contexto de un nivel: los campos hermanos (para las plantillas de los
// calculados), la fila de origen si es la fila de un espejo, con el nodo de su grupo, y el número de la
// fila (para numerar 1.1, 1.2… las filas de una lista dentro de ella).
type alcanceReporte struct {
	hermanos   []*Nodo
	origen     *filaOrigen
	nodoOrigen *Nodo
	numero     string
}

// bloquesDe arma los bloques de unos campos sobre una fila de datos: los campos simples seguidos van en
// un bloque de pares etiqueta-valor, y cada grupo, lista o matriz en los suyos. Con titulo, el primer
// bloque lo lleva.
func (a *armadorReporte) bloquesDe(hijos []*Nodo, fila Datos, alcance alcanceReporte, nivel int, titulo string) []bloqueReporte {
	bloques := []bloqueReporte{}
	campos := []campoReporte{}
	cerrar := func() {
		if len(campos) > 0 {
			bloques = append(bloques, bloqueReporte{Nivel: nivel, Campos: campos})
			campos = []campoReporte{}
		}
	}
	alcance.hermanos = hijos
	for _, hijo := range hijos {
		if !hijo.visible(fila) {
			continue
		}
		switch {
		case !hijo.EsCampo():
			cerrar()
			subdatos, _ := comoObjeto(fila[hijo.Clave()])
			bloques = append(bloques, a.bloquesDe(hijo.Hijos, subdatos, alcance, nivel, hijo.Nombre)...)
		case hijo.Dato.Tipo == TipoRepetible:
			cerrar()
			bloques = append(bloques, a.repetible(hijo, fila, alcance, nivel)...)
		case hijo.Dato.Tipo == TipoMatriz:
			cerrar()
			subdatos, _ := comoObjeto(fila[hijo.Clave()])
			bloques = append(bloques, matrizReporte(hijo, subdatos, nivel))
		default:
			valor := a.resolver(hijo, fila, alcance)
			campos = append(campos, campoReporte{Etiqueta: hijo.Nombre, Valor: valor.texto})
			if valor.detalle != nil {
				campos = append(campos, *valor.detalle)
			}
		}
	}
	cerrar()
	if titulo != "" {
		if len(bloques) > 0 && bloques[0].Titulo == "" {
			bloques[0].Titulo = titulo
		} else {
			bloques = append([]bloqueReporte{{Titulo: titulo, Nivel: nivel}}, bloques...)
		}
	}
	return bloques
}

// ---------------------------------------------------------------------------
// Valores
// ---------------------------------------------------------------------------

// valorReporte es un campo resuelto: su texto y, si es una cifra, el número (para alinearla, sumarla y
// agrupar sus miles como las demás de la columna). detalle es un segundo par etiqueta-valor (la
// descripción de la alternativa elegida).
type valorReporte struct {
	texto     string
	numero    *float64
	decimales *int
	detalle   *campoReporte
}

func textoReporte(texto string) valorReporte {
	if strings.TrimSpace(texto) == "" {
		return valorReporte{texto: vacioReporte}
	}
	return valorReporte{texto: texto}
}

func numeroReporte(numero float64, decimales *int) valorReporte {
	return valorReporte{texto: formatoNumero(numero, decimales, false), numero: &numero, decimales: decimales}
}

// resolver da el valor de un campo de la fila, según su tipo.
func (a *armadorReporte) resolver(nodo *Nodo, fila Datos, alcance alcanceReporte) valorReporte {
	valor := fila[nodo.Clave()]
	switch nodo.Dato.Tipo {
	case TipoNumerico:
		if numero, esNumero := comoNumero(valor); esNumero {
			return numeroReporte(numero, nodo.Dato.Decimales)
		}
	case TipoCatalogo:
		return a.catalogo(nodo, valor)
	case TipoCasilla:
		if marcada, _ := valor.(bool); marcada {
			return valorReporte{texto: "Sí"}
		}
		return valorReporte{texto: "No"}
	case TipoDocumento:
		referencia, _ := comoObjeto(valor)
		return textoReporte(textoPlano(referencia["nombre"]))
	case TipoReferencia:
		return a.referencia(nodo, valor, alcance)
	case TipoCalculado:
		return a.calculado(nodo, fila, alcance)
	}
	return textoReporte(textoPlano(valor))
}

// catalogo muestra la opción como en el formulario; las de un catálogo con varias opciones, solo con el
// nombre, una por línea, como las casillas del formulario.
func (a *armadorReporte) catalogo(nodo *Nodo, valor interface{}) valorReporte {
	codigos := idsReferenciados(valor)
	if nodo.Dato.Multiple {
		nombres := make([]string, 0, len(codigos))
		for _, codigo := range codigos {
			nombres = append(nombres, a.nombreEnCatalogo(nodo.Dato.Catalogo, codigo, nodo.Dato.SinCodigo))
		}
		return textoReporte(strings.Join(nombres, "\n"))
	}
	if len(codigos) == 0 {
		return textoReporte("")
	}
	return textoReporte(a.etiquetaEnCatalogo(nodo.Dato.Catalogo, codigos[0], nodo.Dato.SinCodigo))
}

// referencia muestra la fila elegida (o, con marcada_en, la marcada en su casilla) con su campo
// mostrar y, con mostrar_detalle, un segundo par con ese campo de la fila.
func (a *armadorReporte) referencia(nodo *Nodo, valor interface{}, alcance alcanceReporte) valorReporte {
	dato := nodo.Dato
	filas, grupo := a.opcionesDeReferencia(dato.OpcionesDesde, alcance)
	elegidas := []Datos{}
	if dato.MarcadaEn != "" {
		for _, fila := range filas {
			if marcada, _ := fila[dato.MarcadaEn].(bool); marcada {
				elegidas = append(elegidas, fila)
				break
			}
		}
	} else {
		for _, id := range idsReferenciados(valor) {
			for _, fila := range filas {
				if idDe(fila) == id {
					elegidas = append(elegidas, fila)
					break
				}
			}
		}
	}
	textos := make([]string, 0, len(elegidas))
	for _, fila := range elegidas {
		textos = append(textos, textoPlano(fila[dato.Mostrar]))
	}
	resultado := textoReporte(strings.Join(textos, "\n"))
	if dato.MostrarDetalle != "" && len(elegidas) == 1 && grupo != nil {
		if campo := grupo.Hijo(dato.MostrarDetalle); campo != nil {
			resultado.detalle = &campoReporte{Etiqueta: campo.Nombre, Valor: textoReporte(textoPlano(elegidas[0][dato.MostrarDetalle])).texto}
		}
	}
	return resultado
}

// opcionesDeReferencia son las filas de opciones_desde ("origen.<grupo>" o "<submodulo>.<grupo>") y el
// nodo de su grupo.
func (a *armadorReporte) opcionesDeReferencia(desde string, alcance alcanceReporte) ([]Datos, *Nodo) {
	if strings.HasPrefix(desde, prefijoOrigen) {
		if alcance.origen == nil || alcance.nodoOrigen == nil {
			return nil, nil
		}
		clave := strings.TrimPrefix(desde, prefijoOrigen)
		return filasDe(alcance.origen.fila[clave]), alcance.nodoOrigen.Hijo(clave)
	}
	filas := []Datos{}
	for _, origen := range a.filasDeOrigen(desde) {
		filas = append(filas, origen.fila)
	}
	return filas, a.rutas[desde]
}

// calculado muestra lo que guardó el normalizador (las operaciones y las plantillas se guardan al
// guardar el submódulo). Los que traen un valor de otro lado (desde) no se guardan: se muestran como el
// campo de donde vienen.
func (a *armadorReporte) calculado(nodo *Nodo, fila Datos, alcance alcanceReporte) valorReporte {
	if nodo.Dato.Desde != "" {
		return a.traido(nodo.Dato.Desde, alcance)
	}
	valor := fila[nodo.Clave()]
	if numero, esNumero := comoNumero(valor); esNumero {
		return numeroReporte(numero, nodo.Dato.Decimales)
	}
	return textoReporte(textoPlano(valor))
}

// traido resuelve desde: "origen.<campo>" de la fila de origen del espejo, "<submodulo>.<campo>" de otro
// submódulo o "<ruta de un grupo>.<campo>" de la fila de ese grupo que contiene la de origen.
func (a *armadorReporte) traido(desde string, alcance alcanceReporte) valorReporte {
	if strings.HasPrefix(desde, prefijoOrigen) {
		if alcance.origen == nil || alcance.nodoOrigen == nil {
			return textoReporte("")
		}
		campo := alcance.nodoOrigen.Hijo(strings.TrimPrefix(desde, prefijoOrigen))
		if campo == nil {
			return textoReporte("")
		}
		return a.resolver(campo, alcance.origen.fila, alcanceReporte{hermanos: alcance.nodoOrigen.Hijos})
	}
	corte := strings.LastIndex(desde, ".")
	if corte < 0 {
		return textoReporte("")
	}
	ruta, clave := desde[:corte], desde[corte+1:]
	grupo := a.rutas[ruta]
	if grupo == nil || grupo.Hijo(clave) == nil {
		return textoReporte("")
	}
	if !strings.Contains(ruta, ".") {
		return a.resolver(grupo.Hijo(clave), a.datos[ruta], alcanceReporte{hermanos: grupo.Hijos})
	}
	for fila := alcance.origen; fila != nil; fila = fila.padre {
		if fila.ruta == ruta {
			return a.resolver(grupo.Hijo(clave), fila.fila, alcanceReporte{hermanos: grupo.Hijos})
		}
	}
	return textoReporte("")
}

// ---------------------------------------------------------------------------
// Catálogos
// ---------------------------------------------------------------------------

// item busca el código en el catálogo. Si el catálogo no se pudo consultar, guarda el error para que el
// reporte no se genere; si ya no existe (404), sigue sin el nombre.
func (a *armadorReporte) item(nombre, codigo string) (ItemCatalogo, bool) {
	catalogo, err := a.catalogos.Catalogo(nombre)
	if err != nil {
		if a.err == nil && ComoErrorNegocio(err).Status != http.StatusNotFound {
			a.err = fmt.Errorf("no se pudo consultar el catálogo %s: %w", nombre, err)
		}
		return ItemCatalogo{}, false
	}
	return catalogo.Buscar(codigo)
}

// nombreEnCatalogo es el nombre del elemento; sin él, el código, o vacioReporte si el código es interno.
func (a *armadorReporte) nombreEnCatalogo(catalogo, codigo string, sinCodigo bool) string {
	if item, existe := a.item(catalogo, codigo); existe {
		return item.Nombre
	}
	return codigoSinNombre(codigo, sinCodigo)
}

// etiquetaEnCatalogo es la opción como en la lista del formulario: «código - nombre», o solo el nombre si
// el código es interno (sin_codigo) o es el mismo nombre.
func (a *armadorReporte) etiquetaEnCatalogo(catalogo, codigo string, sinCodigo bool) string {
	item, existe := a.item(catalogo, codigo)
	switch {
	case !existe:
		return codigoSinNombre(codigo, sinCodigo)
	case sinCodigo || item.Codigo == item.Nombre:
		return item.Nombre
	default:
		return item.Codigo + " - " + item.Nombre
	}
}

func codigoSinNombre(codigo string, sinCodigo bool) string {
	if sinCodigo {
		return vacioReporte
	}
	return codigo
}

// ---------------------------------------------------------------------------
// Listas
// ---------------------------------------------------------------------------

// filaOrigen es una fila de un grupo de origen, con su número (1, 1.2…), la ruta de su grupo y la fila
// que la contiene.
type filaOrigen struct {
	fila   Datos
	numero string
	ruta   string
	padre  *filaOrigen
}

// filasDeOrigen devuelve, en orden, las filas de la ruta "<submodulo>.<grupo>[.<subgrupo>…]".
func (a *armadorReporte) filasDeOrigen(ruta string) []*filaOrigen {
	partes := strings.Split(ruta, ".")
	filas := []*filaOrigen{{fila: a.datos[partes[0]], ruta: partes[0]}}
	for _, clave := range partes[1:] {
		hijas := []*filaOrigen{}
		for _, padre := range filas {
			for i, fila := range filasDe(padre.fila[clave]) {
				hijas = append(hijas, &filaOrigen{fila: fila, numero: numeroHijo(padre.numero, i), ruta: padre.ruta + "." + clave, padre: padre})
			}
		}
		filas = hijas
	}
	return filas
}

func numeroHijo(base string, indice int) string {
	if base == "" {
		return strconv.Itoa(indice + 1)
	}
	return base + "." + strconv.Itoa(indice+1)
}

// filaRepetible es una fila de una lista: su número, lo que muestra si es un espejo (etiqueta), el
// código de su elemento (columna_codigo) y su fila de origen.
type filaRepetible struct {
	fila     Datos
	numero   string
	etiqueta string
	codigo   string
	origen   *filaOrigen
}

// filasDeRepetible da las filas de una lista. Las de un espejo de otro grupo van en el orden de su
// origen, y las de un espejo de catálogo, en el del catálogo (las agregadas, al final). En un espejo con
// filas_opcionales solo van las que se llenaron.
func (a *armadorReporte) filasDeRepetible(nodo *Nodo, filaPadre Datos, alcance alcanceReporte) []filaRepetible {
	propias := filasDe(filaPadre[nodo.Clave()])
	filas := []filaRepetible{}
	if nodo.Dato.EspejoDe == "" {
		for i, fila := range propias {
			filas = append(filas, filaRepetible{fila: fila, numero: numeroHijo(alcance.numero, i)})
		}
		return filas
	}
	if nombre, esCatalogo := catalogoDeRuta(nodo.Dato.EspejoDe); esCatalogo {
		return a.filasDeEspejoCatalogo(nodo, nombre, propias)
	}
	for _, origen := range a.filasDeOrigen(nodo.Dato.EspejoDe) {
		propia := Datos{}
		for _, fila := range propias {
			if textoPlano(fila["origen"]) == idDe(origen.fila) {
				propia = fila
				break
			}
		}
		if nodo.Dato.FilasOpcionales && !tieneInformacion(nodo.Hijos, propia) {
			continue
		}
		filas = append(filas, filaRepetible{fila: propia, numero: origen.numero, etiqueta: textoReporte(textoPlano(origen.fila[nodo.Dato.Mostrar])).texto, origen: origen})
	}
	return filas
}

// filasDeEspejoCatalogo: la fila de un elemento muestra su campo mostrar; la que no es de un elemento
// («Otra», «Otro»), lo que se escribió en «¿Cuál?». Con columna_codigo, el código del elemento o, en las
// agregadas, el que se escribió.
func (a *armadorReporte) filasDeEspejoCatalogo(nodo *Nodo, nombre string, propias []Datos) []filaRepetible {
	dato := nodo.Dato
	elementos := map[string]Datos{}
	posiciones := map[string]int{}
	if catalogo, err := a.catalogos.Catalogo(nombre); err == nil {
		for i, elemento := range filasDeCatalogo(catalogo) {
			elementos[idDe(elemento)] = elemento
			posiciones[idDe(elemento)] = i
		}
	} else if a.err == nil && ComoErrorNegocio(err).Status != http.StatusNotFound {
		a.err = fmt.Errorf("no se pudo consultar el catálogo %s: %w", nombre, err)
	}
	posicion := func(fila Datos) int {
		if i, existe := posiciones[textoPlano(fila["origen"])]; existe {
			return i
		}
		return len(posiciones)
	}
	ordenadas := append([]Datos(nil), propias...)
	sort.SliceStable(ordenadas, func(i, j int) bool { return posicion(ordenadas[i]) < posicion(ordenadas[j]) })

	filas := []filaRepetible{}
	for _, fila := range ordenadas {
		origen := textoPlano(fila["origen"])
		if dato.FilasOpcionales && !filaObligatoria(nodo, origen) && !tieneInformacion(nodo.Hijos, fila) {
			continue
		}
		elemento, esElemento := elementos[origen]
		etiqueta := strings.TrimSpace(textoPlano(fila[claveCual]))
		if etiqueta == "" && esElemento {
			etiqueta = textoPlano(elemento[dato.Mostrar])
		}
		if etiqueta == "" {
			etiqueta = origen
		}
		armada := filaRepetible{fila: fila, etiqueta: etiqueta}
		if dato.ColumnaCodigo != nil {
			armada.codigo = textoPlano(fila[dato.ColumnaCodigo.Campo])
			if esElemento {
				armada.codigo = origen
			}
			armada.codigo = textoReporte(armada.codigo).texto
		}
		filas = append(filas, armada)
	}
	return filas
}

// repetible arma una lista como fichas (un bloque por fila, para filas con listas dentro o con varios
// textos largos) o como tabla (una fila por fila; si todos sus campos están en grupos, una tabla por
// grupo, como en el Cronograma).
func (a *armadorReporte) repetible(nodo *Nodo, filaPadre Datos, alcance alcanceReporte, nivel int) []bloqueReporte {
	dato := nodo.Dato
	filas := a.filasDeRepetible(nodo, filaPadre, alcance)
	if len(filas) == 0 {
		return []bloqueReporte{{Titulo: nodo.Nombre, Nivel: nivel, Texto: "Sin registros."}}
	}
	_, espejoCatalogo := catalogoDeRuta(dato.EspejoDe)
	columnaCodigo := ""
	if espejoCatalogo && dato.ColumnaCodigo != nil {
		columnaCodigo = dato.ColumnaCodigo.Nombre
	}
	var nodoOrigen *Nodo
	if dato.EspejoDe != "" && !espejoCatalogo {
		nodoOrigen = a.rutas[dato.EspejoDe]
	}
	// No se repite lo que ya muestra la fila: el «¿Cuál?» y el código de un espejo de catálogo, ni un
	// calculado que trae lo mismo que muestra el espejo.
	hijos := []*Nodo{}
	multilinea, conRepetibles, conGrupos, todosGrupos := 0, false, false, true
	for _, hijo := range nodo.Hijos {
		clave := hijo.Clave()
		if espejoCatalogo && (clave == claveCual || (dato.ColumnaCodigo != nil && clave == dato.ColumnaCodigo.Campo)) {
			continue
		}
		if dato.Mostrar != "" && hijo.Dato.Desde == prefijoOrigen+dato.Mostrar {
			continue
		}
		hijos = append(hijos, hijo)
		if hijo.Dato.Multilinea {
			multilinea++
		}
		conRepetibles = conRepetibles || hijo.Dato.Tipo == TipoRepetible
		conGrupos = conGrupos || !hijo.EsCampo()
		todosGrupos = todosGrupos && !hijo.EsCampo()
	}
	alcanceDe := func(fila filaRepetible) alcanceReporte {
		return alcanceReporte{origen: fila.origen, nodoOrigen: nodoOrigen, numero: fila.numero}
	}

	if conRepetibles || (!conGrupos && multilinea >= 2) {
		bloques := []bloqueReporte{{Titulo: nodo.Nombre, Nivel: nivel}}
		for _, fila := range filas {
			titulo := fila.etiqueta
			if !espejoCatalogo {
				titulo = strings.TrimSpace(dato.EtiquetaFila + " " + fila.numero)
			}
			simples := []*Nodo{}
			for _, hijo := range hijos {
				if hijo.Dato.Tipo != TipoRepetible {
					simples = append(simples, hijo)
				}
			}
			antes := []campoReporte{}
			if columnaCodigo != "" {
				antes = append(antes, campoReporte{Etiqueta: columnaCodigo, Valor: fila.codigo})
			}
			if fila.etiqueta != "" && !espejoCatalogo {
				antes = append(antes, campoReporte{Etiqueta: dato.EtiquetaFila, Valor: fila.etiqueta})
			}
			bloques = append(bloques, anteponerCampos(a.bloquesDe(simples, fila.fila, alcanceDe(fila), nivelReporte(nivel+1), titulo), antes)...)
			for _, anidado := range hijos {
				if anidado.Dato.Tipo == TipoRepetible && anidado.visible(fila.fila) {
					bloques = append(bloques, a.repetible(anidado, fila.fila, alcanceDe(fila), nivelReporte(nivel+2))...)
				}
			}
		}
		return bloques
	}

	tabla := tablaRepetible{armador: a, dato: dato, filas: filas, alcanceDe: alcanceDe}
	tabla.cabeza = []columnaReporte{}
	if !espejoCatalogo && (multilinea > 0 || dato.EspejoDe != "") {
		tabla.conNumero = true
		tabla.cabeza = append(tabla.cabeza, columnaReporte{Nombre: "N.º"})
	}
	if columnaCodigo != "" {
		tabla.conCodigo = true
		tabla.cabeza = append(tabla.cabeza, columnaReporte{Nombre: columnaCodigo})
	}
	if dato.EspejoDe != "" {
		tabla.cabeza = append(tabla.cabeza, columnaReporte{Nombre: dato.EtiquetaFila})
	}
	if len(hijos) > 0 && todosGrupos {
		bloques := []bloqueReporte{{Titulo: nodo.Nombre, Nivel: nivel}}
		for _, grupo := range hijos {
			clave := grupo.Clave()
			bloques = append(bloques, tabla.armar(grupo.Nombre, grupo.Hijos, nivelReporte(nivel+1), func(fila Datos) Datos {
				subdatos, _ := comoObjeto(fila[clave])
				return subdatos
			}))
		}
		return bloques
	}
	return []bloqueReporte{tabla.armar(nodo.Nombre, hijos, nivel, func(fila Datos) Datos { return fila })}
}

// anteponerCampos pone los campos al comienzo del primer bloque de una ficha; si ese bloque es una tabla,
// van en uno nuevo que toma su título.
func anteponerCampos(bloques []bloqueReporte, campos []campoReporte) []bloqueReporte {
	if len(campos) == 0 || len(bloques) == 0 {
		return bloques
	}
	if len(bloques[0].Columnas) == 0 && bloques[0].Texto == "" {
		bloques[0].Campos = append(campos, bloques[0].Campos...)
		return bloques
	}
	nuevo := bloqueReporte{Titulo: bloques[0].Titulo, Nivel: bloques[0].Nivel, Campos: campos}
	bloques[0].Titulo = ""
	return append([]bloqueReporte{nuevo}, bloques...)
}

func nivelReporte(nivel int) int {
	if nivel > nivelMaximoReporte {
		return nivelMaximoReporte
	}
	return nivel
}

// tablaRepetible arma las tablas de una lista: antes de los campos, el número de la fila (N.º), el
// código de su elemento y lo que muestra el espejo.
type tablaRepetible struct {
	armador   *armadorReporte
	dato      Dato
	filas     []filaRepetible
	alcanceDe func(filaRepetible) alcanceReporte
	cabeza    []columnaReporte
	conNumero bool
	conCodigo bool
}

// armar arma la tabla de unos campos; filaDe da, de cada fila, los datos de esos campos. Solo van los
// campos que aplican (solo_si) en alguna fila. Una columna es de cifras si todas sus celdas con valor lo
// son; sus miles de cuatro cifras se agrupan si alguna tiene cinco o más, para que se alineen.
func (t tablaRepetible) armar(titulo string, campos []*Nodo, nivel int, filaDe func(Datos) Datos) bloqueReporte {
	aplican := []*Nodo{}
	for _, campo := range campos {
		for _, fila := range t.filas {
			if campo.visible(filaDe(fila.fila)) {
				aplican = append(aplican, campo)
				break
			}
		}
	}
	valores := make([][]valorReporte, len(t.filas))
	for i, fila := range t.filas {
		datos := filaDe(fila.fila)
		alcance := t.alcanceDe(fila)
		alcance.hermanos = campos
		for _, campo := range aplican {
			valor := valorReporte{texto: vacioReporte}
			if campo.visible(datos) {
				valor = t.armador.resolver(campo, datos, alcance)
			}
			valores[i] = append(valores[i], valor)
		}
	}
	numerica := make([]bool, len(aplican))
	for j := range aplican {
		alguna, todas, grande := false, true, false
		for i := range t.filas {
			valor := valores[i][j]
			switch {
			case valor.numero != nil:
				alguna = true
				grande = grande || math.Abs(*valor.numero) >= 10000
			case valor.texto != vacioReporte:
				todas = false
			}
		}
		numerica[j] = alguna && todas
		if numerica[j] && grande {
			for i := range t.filas {
				if valor := &valores[i][j]; valor.numero != nil {
					valor.texto = formatoNumero(*valor.numero, valor.decimales, true)
				}
			}
		}
	}

	columnas := append([]columnaReporte{}, t.cabeza...)
	for j, campo := range aplican {
		columnas = append(columnas, columnaReporte{Nombre: campo.Nombre, Numero: numerica[j]})
	}
	bloque := bloqueReporte{Titulo: titulo, Nivel: nivel, Columnas: columnas, NumColumnas: len(columnas), Compacta: len(columnas) >= 8}
	for i, fila := range t.filas {
		celdas := []celdaReporte{}
		if t.conNumero {
			celdas = append(celdas, celdaReporte{Valor: fila.numero})
		}
		if t.conCodigo {
			celdas = append(celdas, celdaReporte{Valor: fila.codigo, Codigo: true})
		}
		if t.dato.EspejoDe != "" {
			celdas = append(celdas, celdaReporte{Valor: fila.etiqueta})
		}
		for j := range aplican {
			celdas = append(celdas, celdaReporte{Valor: valores[i][j].texto, Numero: numerica[j]})
		}
		bloque.Filas = append(bloque.Filas, filaReporte{Celdas: celdas})
	}
	if t.dato.Totales != nil && t.dato.Totales.Columnas {
		bloque.Pie = t.totales(valores, numerica)
	}
	return bloque
}

// totales es la fila de totales de un espejo (totales.columnas): la suma de cada columna de cifras.
func (t tablaRepetible) totales(valores [][]valorReporte, numerica []bool) []celdaReporte {
	titulo := t.dato.Totales.TituloColumnas
	if titulo == "" {
		titulo = "Total"
	}
	pie := []celdaReporte{}
	for i := range t.cabeza {
		celda := celdaReporte{}
		if i == 0 {
			celda.Valor = titulo
		}
		pie = append(pie, celda)
	}
	for j, esNumerica := range numerica {
		if !esNumerica {
			pie = append(pie, celdaReporte{})
			continue
		}
		suma := 0.0
		var decimales *int
		for i := range valores {
			if valor := valores[i][j]; valor.numero != nil {
				suma += *valor.numero
				if decimales == nil {
					decimales = valor.decimales
				}
			}
		}
		pie = append(pie, celdaReporte{Valor: formatoNumero(suma, decimales, true), Numero: true})
	}
	if len(t.cabeza) == 0 && len(pie) > 0 && !pie[0].Numero {
		pie[0].Valor = titulo
	}
	return pie
}

// matrizReporte arma una matriz con sus totales. Si tiene más columnas que filas se voltea (sus columnas
// van como filas, agrupadas), para que quepa a lo ancho de la hoja. Las celdas vacías cuentan como 0.
func matrizReporte(nodo *Nodo, valor Datos, nivel int) bloqueReporte {
	dato := nodo.Dato
	totales := Totales{}
	if dato.Totales != nil {
		totales = *dato.Totales
	}
	tituloFilas, tituloColumnas := totales.TituloFilas, totales.TituloColumnas
	if tituloFilas == "" {
		tituloFilas = "Total"
	}
	if tituloColumnas == "" {
		tituloColumnas = "Total"
	}
	celda := func(fila, columna string) float64 {
		celdas, _ := comoObjeto(valor[fila])
		numero, _ := comoNumero(celdas[columna])
		return numero
	}
	cifra := func(numero float64) celdaReporte {
		return celdaReporte{Valor: formatoNumero(numero, dato.Decimales, true), Numero: true}
	}
	columnas := []ElementoClave{}
	for _, grupo := range dato.GruposColumnas {
		columnas = append(columnas, grupo.Columnas...)
	}
	bloque := bloqueReporte{Titulo: nodo.Nombre, Nivel: nivel, Compacta: true, Columnas: []columnaReporte{{}}}

	if len(columnas) > len(dato.Filas) {
		for _, fila := range dato.Filas {
			bloque.Columnas = append(bloque.Columnas, columnaReporte{Nombre: fila.Nombre, Numero: true})
		}
		if totales.Columnas {
			bloque.Columnas = append(bloque.Columnas, columnaReporte{Nombre: tituloColumnas, Numero: true})
		}
		for _, grupo := range dato.GruposColumnas {
			if grupo.Nombre != "" {
				bloque.Filas = append(bloque.Filas, filaReporte{Seccion: grupo.Nombre})
			}
			for _, columna := range grupo.Columnas {
				celdas, suma := []celdaReporte{{Valor: columna.Nombre}}, 0.0
				for _, fila := range dato.Filas {
					numero := celda(fila.Clave, columna.Clave)
					suma += numero
					celdas = append(celdas, cifra(numero))
				}
				if totales.Columnas {
					celdas = append(celdas, cifra(suma))
				}
				bloque.Filas = append(bloque.Filas, filaReporte{Celdas: celdas})
			}
		}
		if totales.Filas {
			pie, total := []celdaReporte{{Valor: tituloFilas}}, 0.0
			for _, fila := range dato.Filas {
				suma := 0.0
				for _, columna := range columnas {
					suma += celda(fila.Clave, columna.Clave)
				}
				total += suma
				pie = append(pie, cifra(suma))
			}
			if totales.Columnas {
				pie = append(pie, cifra(total))
			}
			bloque.Pie = pie
		}
	} else {
		for _, grupo := range dato.GruposColumnas {
			for _, columna := range grupo.Columnas {
				nombre := columna.Nombre
				if grupo.Nombre != "" && len(dato.GruposColumnas) > 1 {
					nombre = grupo.Nombre + " - " + columna.Nombre
				}
				bloque.Columnas = append(bloque.Columnas, columnaReporte{Nombre: nombre, Numero: true})
			}
		}
		if totales.Filas {
			bloque.Columnas = append(bloque.Columnas, columnaReporte{Nombre: tituloFilas, Numero: true})
		}
		for _, fila := range dato.Filas {
			celdas, suma := []celdaReporte{{Valor: fila.Nombre}}, 0.0
			for _, columna := range columnas {
				numero := celda(fila.Clave, columna.Clave)
				suma += numero
				celdas = append(celdas, cifra(numero))
			}
			if totales.Filas {
				celdas = append(celdas, cifra(suma))
			}
			bloque.Filas = append(bloque.Filas, filaReporte{Celdas: celdas})
		}
		if totales.Columnas {
			pie, total := []celdaReporte{{Valor: tituloColumnas}}, 0.0
			for _, columna := range columnas {
				suma := 0.0
				for _, fila := range dato.Filas {
					suma += celda(fila.Clave, columna.Clave)
				}
				total += suma
				pie = append(pie, cifra(suma))
			}
			if totales.Filas {
				pie = append(pie, cifra(total))
			}
			bloque.Pie = pie
		}
	}
	bloque.NumColumnas = len(bloque.Columnas)
	return bloque
}

// ---------------------------------------------------------------------------
// Formatos
// ---------------------------------------------------------------------------

// formatoNumero escribe la cifra en español: coma decimal y punto de miles. Las de cuatro cifras van sin
// punto (1950, 2027), salvo con agruparCuatro (en una columna con cifras de cinco o más, para que se
// alineen). Sin decimales en la plantilla, se muestran los que se escribieron.
func formatoNumero(numero float64, decimales *int, agruparCuatro bool) string {
	cifras := 6
	if decimales != nil {
		cifras = *decimales
	}
	entero, fraccion, _ := strings.Cut(strconv.FormatFloat(numero, 'f', cifras, 64), ".")
	fraccion = strings.TrimRight(fraccion, "0")
	signo := ""
	if strings.HasPrefix(entero, "-") {
		signo, entero = "-", entero[1:]
	}
	if entero == "0" && fraccion == "" {
		signo = ""
	}
	if len(entero) > 4 || (agruparCuatro && len(entero) == 4) {
		var agrupado strings.Builder
		for i, digito := range entero {
			if i > 0 && (len(entero)-i)%3 == 0 {
				agrupado.WriteByte('.')
			}
			agrupado.WriteRune(digito)
		}
		entero = agrupado.String()
	}
	if fraccion == "" {
		return signo + entero
	}
	return signo + entero + "," + fraccion
}

var mesesReporte = [...]string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}

// zonaColombia es la hora de Colombia (UTC-5, sin horario de verano), fija para no depender de la base
// de zonas horarias del contenedor.
var zonaColombia = time.FixedZone("COT", -5*60*60)

// fechaReporte es la fecha de aprobación en texto (3 de diciembre de 2026): la del último cambio de un
// submódulo, que es el último veredicto de la OAP, porque después de aprobada nadie edita la iniciativa.
func fechaReporte(submodulos map[string]SubmoduloIniciativa) string {
	ultima := time.Time{}
	for _, submodulo := range submodulos {
		if fecha, err := time.Parse(time.RFC3339, submodulo.FechaModificacion); err == nil && fecha.After(ultima) {
			ultima = fecha
		}
	}
	if ultima.IsZero() {
		ultima = time.Now()
	}
	ultima = ultima.In(zonaColombia)
	return fmt.Sprintf("%d de %s de %d", ultima.Day(), mesesReporte[ultima.Month()-1], ultima.Year())
}

// responsableReporte es el nombre del responsable como lo muestra el listado: el que se guardó al
// crear la iniciativa.
func responsableReporte(plan *Plan) string {
	if nombre := strings.TrimSpace(plan.ResponsableNombre); nombre != "" {
		return nombre
	}
	return vacioReporte
}
