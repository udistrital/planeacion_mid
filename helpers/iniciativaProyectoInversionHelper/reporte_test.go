package iniciativaProyectoInversionHelper

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Datos del reporte
// ---------------------------------------------------------------------------

// contextoDeEjemplo es la iniciativa de ejemplo como queda guardada (normalizada), aprobada el 3 de
// diciembre de 2026 a las 3:15 p. m. (hora de Colombia).
func contextoDeEjemplo(t *testing.T) *contextoIniciativa {
	t.Helper()
	definicion := definicionDePrueba(t)
	normalizador := NuevoNormalizador(catalogosDePrueba())
	ejemplo := iniciativaDeEjemplo(t)
	submodulos := map[string]SubmoduloIniciativa{}
	for _, nodo := range definicion.Submodulos() {
		submodulos[nodo.Clave()] = SubmoduloIniciativa{
			Submodulo:         nodo.Clave(),
			Datos:             normalizador.Normalizar(nodo, ejemplo[nodo.Clave()]),
			FechaModificacion: "2026-12-03T20:15:00.000Z",
		}
	}
	plan := &Plan{ID: "plan-1", Nombre: "Iniciativa de ejemplo", Responsable: responsableDePrueba, ResponsableNombre: personasDePrueba[responsableDePrueba]}
	return &contextoIniciativa{plan: plan, definicion: definicion, submodulos: submodulos}
}

func armarDeEjemplo(t *testing.T, ctx *contextoIniciativa) *datosReporte {
	t.Helper()
	reporte, err := armarReporte(ctx, catalogosDePrueba())
	if err != nil {
		t.Fatal(err)
	}
	return reporte
}

func submoduloDelReporte(t *testing.T, reporte *datosReporte, nombre string) submoduloReporte {
	t.Helper()
	for _, modulo := range reporte.Modulos {
		for _, submodulo := range modulo.Submodulos {
			if submodulo.Nombre == nombre {
				return submodulo
			}
		}
	}
	t.Fatalf("el reporte no tiene el submódulo %q", nombre)
	return submoduloReporte{}
}

// bloqueConTitulo devuelve el bloque con ese título; con "", el primero sin título.
func bloqueConTitulo(t *testing.T, submodulo submoduloReporte, titulo string) bloqueReporte {
	t.Helper()
	for _, bloque := range submodulo.Bloques {
		if bloque.Titulo == titulo {
			return bloque
		}
	}
	t.Fatalf("%s no tiene un bloque con título %q", submodulo.Nombre, titulo)
	return bloqueReporte{}
}

func valorDe(t *testing.T, bloque bloqueReporte, etiqueta string) string {
	t.Helper()
	for _, campo := range bloque.Campos {
		if campo.Etiqueta == etiqueta {
			return campo.Valor
		}
	}
	t.Fatalf("el bloque %q no tiene el campo %q: %+v", bloque.Titulo, etiqueta, bloque.Campos)
	return ""
}

func textosDe(celdas []celdaReporte) []string {
	textos := make([]string, 0, len(celdas))
	for _, celda := range celdas {
		textos = append(textos, celda.Valor)
	}
	return textos
}

func nombresDe(columnas []columnaReporte) []string {
	nombres := make([]string, 0, len(columnas))
	for _, columna := range columnas {
		nombres = append(nombres, columna.Nombre)
	}
	return nombres
}

func exigirIgual(t *testing.T, que string, obtenido, esperado interface{}) {
	t.Helper()
	if !reflect.DeepEqual(obtenido, esperado) {
		t.Fatalf("%s:\n obtenido %q\n esperado %q", que, obtenido, esperado)
	}
}

func TestLaPortadaLlevaElNombreLaFechaDeAprobacionYElResponsable(t *testing.T) {
	reporte := armarDeEjemplo(t, contextoDeEjemplo(t))
	exigirIgual(t, "portada", reporte.Iniciativa, portadaReporte{Nombre: "Iniciativa de ejemplo", Fecha: "3 de diciembre de 2026", Responsable: "LAURA GOMEZ RIOS"})
	exigirIgual(t, "módulos", []string{reporte.Modulos[0].Nombre, reporte.Modulos[1].Nombre}, []string{"Identificación", "Preparación"})
}

// Sin el nombre del responsable (Terceros no lo dio al crearla), la portada muestra vacioReporte, no
// el documento.
func TestSinElNombreDelResponsableLaPortadaMuestraVacio(t *testing.T) {
	ctx := contextoDeEjemplo(t)
	ctx.plan.ResponsableNombre = " "
	exigirIgual(t, "responsable", armarDeEjemplo(t, ctx).Iniciativa.Responsable, vacioReporte)
}

// Como en la lista del formulario: «código - nombre»; solo el nombre si el código es interno, en los de
// varias opciones y en un calculado que busca el nombre en un catálogo.
func TestLosCatalogosSeMuestranComoEnElFormulario(t *testing.T) {
	reporte := armarDeEjemplo(t, contextoDeEjemplo(t))
	nombre := bloqueConTitulo(t, submoduloDelReporte(t, reporte, "Nombre"), "")
	exigirIgual(t, "producto", valorDe(t, nombre, "Producto principal del proyecto"), "2202095 - Sedes de instituciones de educación dotadas")

	localizacion := bloqueConTitulo(t, submoduloDelReporte(t, reporte, "Localización"), "Localización de la alternativa")
	exigirIgual(t, "municipio (sin_codigo)", valorDe(t, localizacion, "Municipio"), "Bogotá D.C.")
	sedes := bloqueConTitulo(t, submoduloDelReporte(t, reporte, "Localización"), "Sedes donde se ejecuta la alternativa")
	exigirIgual(t, "sedes (multiple)", valorDe(t, sedes, "Sedes"), "Sede de prueba\nOtra")

	cadena := bloqueConTitulo(t, submoduloDelReporte(t, reporte, "Cadena de valor"), "Objetivo específico 1")
	exigirIgual(t, "indicador", valorDe(t, cadena, "Indicador de producto"), "220209500 - Sedes de instituciones de educación superior dotadas")
	exigirIgual(t, "unidad de medida (plantilla con catálogo)", valorDe(t, cadena, "Unidad de medida"), "Número")
}

// Fuentes de financiación: el código va en su columna, las filas en el orden del catálogo y la fuente
// agregada al final, con lo que se escribió en «¿Cuál?» y sin código.
func TestLasFuentesLlevanSuCodigoEnElOrdenDelCatalogo(t *testing.T) {
	ctx := contextoDeEjemplo(t)
	fuentes := ctx.submodulos["fuentes_financiacion"]
	filas := fuentes.Datos["fuentes"].([]interface{})
	for i, j := 0, len(filas)-1; i < j; i, j = i+1, j-1 {
		filas[i], filas[j] = filas[j], filas[i]
	}
	tabla := submoduloDelReporte(t, armarDeEjemplo(t, ctx), "Fuentes de financiación").Bloques[0]
	exigirIgual(t, "título repetido", tabla.Titulo, "")
	exigirIgual(t, "columnas", nombresDe(tabla.Columnas)[:3], []string{"Código", "Fuente de financiación", "Año 0"})
	codigos, nombres := []string{}, []string{}
	for _, fila := range tabla.Filas {
		if !fila.Celdas[0].Codigo {
			t.Fatalf("la celda del código no está marcada: %+v", fila.Celdas[0])
		}
		codigos = append(codigos, fila.Celdas[0].Valor)
		nombres = append(nombres, fila.Celdas[1].Valor)
	}
	exigirIgual(t, "códigos", codigos, []string{"1-100-I013", "1-200-I066", "3-100-I006", vacioReporte})
	exigirIgual(t, "fuente agregada", nombres[3], "Recursos de cooperación con el Ministerio de Educación Nacional")
	exigirIgual(t, "cifras", tabla.Filas[0].Celdas[2], celdaReporte{Valor: "2.000.000.000", Numero: true})
}

// Lo que se trae de otro submódulo se muestra como el campo de donde viene: el objetivo general, el
// producto de la fila de la Cadena de valor que contiene la actividad y los costos por año.
func TestLoTraidoDeOtroSubmoduloSeMuestraComoEnSuOrigen(t *testing.T) {
	reporte := armarDeEjemplo(t, contextoDeEjemplo(t))
	cadena := submoduloDelReporte(t, reporte, "Cadena de valor")
	if valor := valorDe(t, cadena.Bloques[0], "Objetivo general"); !strings.HasPrefix(valor, "Fortalecer los componentes tecnológicos") {
		t.Fatalf("objetivo general = %q", valor)
	}

	cronograma := submoduloDelReporte(t, reporte, "Cronograma de actividades físicas y financieras")
	titulos := []string{}
	for _, bloque := range cronograma.Bloques {
		titulos = append(titulos, bloque.Titulo)
	}
	exigirIgual(t, "una tabla por grupo", titulos, []string{"Actividades", "Programación física", "Programación financiera"})
	financiera := cronograma.Bloques[2]
	exigirIgual(t, "nivel", financiera.Nivel, 2)
	exigirIgual(t, "columnas", nombresDe(financiera.Columnas), []string{"N.º", "Actividad", "Año 0", "Año 1", "Año 2", "Año 3", "Valor total"})
	primera := textosDe(financiera.Filas[0].Celdas)
	exigirIgual(t, "costos traídos", append([]string{primera[0]}, primera[2:]...), []string{"1.1", "1.200.000.000", "800.000.000", "600.000.000", vacioReporte, "2.600.000.000"})

	presupuesto := submoduloDelReporte(t, reporte, "Presupuesto inicial de la alternativa seleccionada").Bloques[0]
	exigirIgual(t, "columnas", nombresDe(presupuesto.Columnas)[:3], []string{"N.º", "Actividad", "Producto"})
	exigirIgual(t, "producto de la fila que contiene la actividad", presupuesto.Filas[0].Celdas[2].Valor, "2202095 - Sedes de instituciones de educación dotadas")
	exigirIgual(t, "totales", textosDe(presupuesto.Pie), []string{"Total", "", "", "3.425.000.000", "3.025.000.000", "2.025.000.000", "1.175.000.000", "9.650.000.000"})
}

// Una lista con otra lista dentro va en fichas: un bloque por fila, con su número y lo que muestra el
// espejo, y la lista de adentro numerada 1.1, 1.2…
func TestLasListasConListasVanEnFichas(t *testing.T) {
	cadena := submoduloDelReporte(t, armarDeEjemplo(t, contextoDeEjemplo(t)), "Cadena de valor")
	ficha := bloqueConTitulo(t, cadena, "Objetivo específico 1")
	exigirIgual(t, "nivel", ficha.Nivel, 2)
	if valor := valorDe(t, ficha, "Objetivo específico"); !strings.HasPrefix(valor, "Fortalecer y modernizar la infraestructura") {
		t.Fatalf("objetivo específico = %q", valor)
	}
	actividades := bloqueConTitulo(t, cadena, "Actividades")
	exigirIgual(t, "nivel de la lista de adentro", actividades.Nivel, 3)
	exigirIgual(t, "número", actividades.Filas[0].Celdas[0].Valor, "1.1")
}

// La matriz con más columnas que filas se voltea, con sus grupos como secciones y sus totales.
func TestLaMatrizAnchaSeVoltea(t *testing.T) {
	poblacion := submoduloDelReporte(t, armarDeEjemplo(t, contextoDeEjemplo(t)), "Población").Bloques[0]
	exigirIgual(t, "título", poblacion.Titulo, "Población afectada por el problema")
	exigirIgual(t, "primera columna", poblacion.Columnas[0].Nombre, "")
	exigirIgual(t, "última columna", poblacion.Columnas[len(poblacion.Columnas)-1].Nombre, "TOTAL DE POBLACIÓN DE REFERENCIA")
	exigirIgual(t, "sección", poblacion.Filas[0].Seccion, "Género")
	exigirIgual(t, "fila", poblacion.Filas[1].Celdas[0].Valor, "Mujeres")
	exigirIgual(t, "total general", poblacion.Pie[len(poblacion.Pie)-1].Valor, "192.335")
	exigirIgual(t, "pie", poblacion.Pie[0].Valor, "SUBTOTALES")
}

func TestElReporteNoMuestraIds(t *testing.T) {
	ctx := contextoDeEjemplo(t)
	contenido, err := json.Marshal(armarDeEjemplo(t, ctx))
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	var recorrer func(valor interface{})
	recorrer = func(valor interface{}) {
		switch v := valor.(type) {
		case map[string]interface{}:
			if id, esTexto := v["id"].(string); esTexto {
				ids[id] = true
			}
			for _, interno := range v {
				recorrer(interno)
			}
		case []interface{}:
			for _, interno := range v {
				recorrer(interno)
			}
		}
	}
	for _, submodulo := range ctx.submodulos {
		recorrer(submodulo.Datos)
	}
	if len(ids) < 10 {
		t.Fatalf("el ejemplo debería tener ids de filas: %v", ids)
	}
	for id := range ids {
		if strings.Contains(string(contenido), `"`+id+`"`) {
			t.Fatalf("el reporte muestra el id %q", id)
		}
	}
}

// Si un catálogo no se puede consultar, el reporte no se arma: no quedarían nombres sino códigos.
func TestSinUnCatalogoElReporteNoSeArma(t *testing.T) {
	caido := NuevosCatalogosConCache(&repoCatalogosContado{err: errorServicio("falla simulada")}, 0)
	if _, err := armarReporte(contextoDeEjemplo(t), caido); err == nil {
		t.Fatal("se esperaba un error")
	}
}

func TestFormatoNumero(t *testing.T) {
	dos := 2
	casos := []struct {
		numero    float64
		decimales *int
		agrupar   bool
		esperado  string
	}{
		{1950, nil, false, "1950"},
		{1950, nil, true, "1.950"},
		{26257, nil, false, "26.257"},
		{2000000000, &dos, false, "2.000.000.000"},
		{1234.5, &dos, false, "1234,5"},
		{4.6282, nil, false, "4,6282"},
		{-74.0653, nil, false, "-74,0653"},
		{0, nil, false, "0"},
		{-0.0000001, nil, false, "0"},
	}
	for _, caso := range casos {
		if obtenido := formatoNumero(caso.numero, caso.decimales, caso.agrupar); obtenido != caso.esperado {
			t.Errorf("formatoNumero(%v, %v) = %q; se esperaba %q", caso.numero, caso.agrupar, obtenido, caso.esperado)
		}
	}
}

// La fecha de aprobación es la del último cambio de un submódulo, en hora de Colombia.
func TestLaFechaEsLaDelUltimoCambioEnHoraDeColombia(t *testing.T) {
	fecha := fechaReporte(map[string]SubmoduloIniciativa{
		"nombre":       {FechaModificacion: "2026-11-28T10:00:00.000Z"},
		"problematica": {FechaModificacion: "2026-12-04T03:30:00.000Z"},
	})
	exigirIgual(t, "fecha", fecha, "3 de diciembre de 2026")
}

// ---------------------------------------------------------------------------
// Generación y consulta
// ---------------------------------------------------------------------------

// renderizadorFalso imita a plantillas_mid: responde un PDF en base64 o el error indicado, y guarda
// los últimos datos que recibió.
type renderizadorFalso struct {
	llamadas   int
	plantillas []string
	datos      *datosReporte
	err        error
}

func (r *renderizadorFalso) Renderizar(plantillaID string, datos interface{}) (string, error) {
	r.llamadas++
	r.plantillas = append(r.plantillas, plantillaID)
	if r.err != nil {
		return "", r.err
	}
	reporte, esReporte := datos.(*datosReporte)
	if !esReporte {
		return "", errors.New("datos inesperados")
	}
	r.datos = reporte
	return base64.StdEncoding.EncodeToString([]byte("%PDF-1.7 reporte de prueba")), nil
}

// Lo diligenciado llega a plantillas_mid escapado para HTML, porque plantillas_mid no lo escapa.
func TestElReporteSeEnviaEscapadoParaHTML(t *testing.T) {
	servicio, repo, renderizador, _ := conReporteDePrueba(t)
	id := crearIniciativaDePrueba(t, servicio).ID
	llevarARevision(t, servicio, id)
	// Después de formularla: al guardar el submódulo Nombre, el nombre del plan se reescribe.
	repo.planes[id].Nombre = `Sedes A & B <b>"nuevas"</b>`
	for _, submodulo := range definicionDePrueba(t).Submodulos() {
		aprobarSubmodulo(t, servicio, id, submodulo.Clave())
	}
	exigirIgual(t, "nombre enviado", renderizador.datos.Iniciativa.Nombre, "Sedes A &amp; B &lt;b&gt;&#34;nuevas&#34;&lt;/b&gt;")

	exigirIgual(t, "responsable enviado", renderizador.datos.Iniciativa.Responsable, "LAURA GOMEZ RIOS")

	datos := &datosReporte{Iniciativa: portadaReporte{Responsable: "Ana <b>&</b>"}, Modulos: []moduloReporte{{Nombre: "M<1>", Submodulos: []submoduloReporte{{Nombre: "S&", Bloques: []bloqueReporte{{
		Titulo: "<t>", Texto: "a<b", Campos: []campoReporte{{Etiqueta: "<e>", Valor: "1 & 2"}},
		Columnas: []columnaReporte{{Nombre: "<c>"}}, Filas: []filaReporte{{Seccion: "<s>"}, {Celdas: []celdaReporte{{Valor: "x>y"}}}},
		Pie: []celdaReporte{{Valor: "<p>"}},
	}}}}}}}
	escaparReporte(datos)
	exigirIgual(t, "responsable escapado", datos.Iniciativa.Responsable, "Ana &lt;b&gt;&amp;&lt;/b&gt;")
	bloque := datos.Modulos[0].Submodulos[0].Bloques[0]
	exigirIgual(t, "textos escapados", []string{datos.Modulos[0].Nombre, datos.Modulos[0].Submodulos[0].Nombre, bloque.Titulo, bloque.Texto,
		bloque.Campos[0].Etiqueta, bloque.Campos[0].Valor, bloque.Columnas[0].Nombre, bloque.Filas[0].Seccion, bloque.Filas[1].Celdas[0].Valor, bloque.Pie[0].Valor},
		[]string{"M&lt;1&gt;", "S&amp;", "&lt;t&gt;", "a&lt;b", "&lt;e&gt;", "1 &amp; 2", "&lt;c&gt;", "&lt;s&gt;", "x&gt;y", "&lt;p&gt;"})
}

// conReporteDePrueba conecta el servicio con un plantillas_mid y un gestor documental falsos, y
// genera el reporte de la aprobación sin segundo plano.
func conReporteDePrueba(t *testing.T) (*Servicio, *repoMemoria, *renderizadorFalso, *gestorMemoria) {
	t.Helper()
	servicio, repo := nuevoServicioDePrueba(t)
	renderizador, gestor := &renderizadorFalso{}, &gestorMemoria{}
	servicio.gestor = gestor
	servicio.plantillas, servicio.plantillaReporte = renderizador, "plantilla-pdf"
	servicio.segundoPlano = func(tarea func()) { tarea() }
	return servicio, repo, renderizador, gestor
}

// aprobarIniciativa la lleva a revisión y la OAP aprueba todos sus submódulos.
func aprobarIniciativa(t *testing.T, servicio *Servicio, iniciativaID string) {
	t.Helper()
	llevarARevision(t, servicio, iniciativaID)
	var vista *SubmoduloVista
	for _, submodulo := range definicionDePrueba(t).Submodulos() {
		vista = aprobarSubmodulo(t, servicio, iniciativaID, submodulo.Clave())
	}
	if vista.EstadoIniciativa == nil || vista.EstadoIniciativa.Codigo != EstadoIniciativaAprobada {
		t.Fatalf("la iniciativa debió quedar aprobada: %+v", vista.EstadoIniciativa)
	}
}

func pedirReporte(t *testing.T, servicio *Servicio, iniciativaID string) *ReporteIniciativa {
	t.Helper()
	reporte, err := servicio.Reporte(iniciativaID, oap())
	if err != nil {
		t.Fatal(err)
	}
	return reporte
}

// verReporteEnListado dice si la fila de la iniciativa en el listado del actor trae ver_reporte.
func verReporteEnListado(t *testing.T, servicio *Servicio, iniciativaID string, actor Actor) bool {
	t.Helper()
	listado, err := servicio.ListarIniciativas(actor)
	if err != nil {
		t.Fatal(err)
	}
	for _, fila := range listado {
		if fila.ID == iniciativaID {
			return fila.VerReporte
		}
	}
	t.Fatalf("%s no ve la iniciativa %s en el listado", actor.Usuario, iniciativaID)
	return false
}

func TestAlAprobarseSeGeneraElReporteUnaSolaVez(t *testing.T) {
	servicio, repo, renderizador, gestor := conReporteDePrueba(t)
	id := crearIniciativaDePrueba(t, servicio).ID
	if resumenDe(t, servicio, id, formulador()).Permisos.VerReporte || verReporteEnListado(t, servicio, id, formulador()) {
		t.Fatal("antes de aprobada no hay reporte")
	}
	aprobarIniciativa(t, servicio, id)

	exigirIgual(t, "enlace en el plan", repo.planes[id].DocumentoID, "uuid-1")
	exigirIgual(t, "plantilla", renderizador.plantillas, []string{"plantilla-pdf"})
	exigirIgual(t, "archivo", gestor.subidos[0].Nombre, nombreArchivoReporte)
	for _, actor := range []Actor{formulador(), jefe(), oap()} {
		if !resumenDe(t, servicio, id, actor).Permisos.VerReporte || !verReporteEnListado(t, servicio, id, actor) {
			t.Fatalf("%s debería ver el reporte", actor.Usuario)
		}
	}
	exigirIgual(t, "reporte", *pedirReporte(t, servicio, id), ReporteIniciativa{Enlace: "uuid-1", Nombre: nombreArchivoReporte})
	pedirReporte(t, servicio, id)
	exigirIgual(t, "generaciones", renderizador.llamadas, 1)
}

// Si el reporte falla al aprobar, la iniciativa queda aprobada igual y el reporte se genera al pedirlo.
func TestSiElReporteFallaAlAprobarseSeGeneraAlPedirlo(t *testing.T) {
	servicio, repo, renderizador, gestor := conReporteDePrueba(t)
	id := crearIniciativaDePrueba(t, servicio).ID
	renderizador.err = errorServicio("falla simulada")
	aprobarIniciativa(t, servicio, id)
	exigirIgual(t, "enlace en el plan", repo.planes[id].DocumentoID, "")

	_, err := servicio.Reporte(id, oap())
	exigirStatus(t, err, http.StatusBadGateway)
	exigirIgual(t, "mensaje", ComoErrorNegocio(err).Mensaje, mensajeReporte)

	renderizador.err = nil
	exigirIgual(t, "reporte", pedirReporte(t, servicio, id).Enlace, "uuid-1")
	pedirReporte(t, servicio, id)
	exigirIgual(t, "subidos", len(gestor.subidos), 1)
	exigirIgual(t, "enlace en el plan", repo.planes[id].DocumentoID, "uuid-1")
}

func TestElReporteEsDeIniciativasAprobadas(t *testing.T) {
	servicio, _, _, _ := conReporteDePrueba(t)
	id := crearIniciativaDePrueba(t, servicio).ID
	_, err := servicio.Reporte(id, oap())
	exigirStatus(t, err, http.StatusConflict)
}

// Sin plantillas_mid configurado, la iniciativa se aprueba igual y el reporte avisa que falta configurarlo.
func TestSinPlantillasMidLaIniciativaSeApruebaIgual(t *testing.T) {
	servicio, repo := nuevoServicioDePrueba(t)
	id := crearIniciativaDePrueba(t, servicio).ID
	aprobarIniciativa(t, servicio, id)
	exigirIgual(t, "enlace en el plan", repo.planes[id].DocumentoID, "")
	_, err := servicio.Reporte(id, oap())
	exigirStatus(t, err, http.StatusInternalServerError)
}

// ---------------------------------------------------------------------------
// Cliente de plantillas_mid
// ---------------------------------------------------------------------------

func TestClientePlantillasEnviaLaPlantillaYLosDatos(t *testing.T) {
	pdf := base64.StdEncoding.EncodeToString([]byte("%PDF-1.7 de prueba"))
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var cuerpo struct {
			PlantillaID string                 `json:"plantilla_id"`
			Data        map[string]interface{} `json:"data"`
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/plantilla/renderizar" || json.NewDecoder(r.Body).Decode(&cuerpo) != nil ||
			cuerpo.PlantillaID != "plantilla-pdf" || cuerpo.Data["nombre"] != "Iniciativa" {
			http.Error(w, "solicitud inesperada", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"Success": true, "Status": 200, "Message": "ok", "Data": pdf})
	}))
	defer servidor.Close()

	obtenido, err := NuevoClientePlantillas(servidor.URL+"/v1/").Renderizar("plantilla-pdf", map[string]string{"nombre": "Iniciativa"})
	if err != nil {
		t.Fatal(err)
	}
	exigirIgual(t, "pdf", obtenido, pdf)
}

func TestClientePlantillasExigeUnPDF(t *testing.T) {
	respuestas := []map[string]interface{}{
		{"Success": true, "Status": 200, "Data": base64.StdEncoding.EncodeToString([]byte("<html>no es un pdf</html>"))},
		// Así responde plantillas_mid cuando la plantilla falla al llenarse.
		{"Success": true, "Status": 200, "Message": "Solicitud exitosa", "Data": ""},
		{"Success": false, "Status": 400, "Message": "Error renderizando la plantilla", "Data": nil},
	}
	for _, respuesta := range respuestas {
		servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(respuesta)
		}))
		_, err := NuevoClientePlantillas(servidor.URL).Renderizar("plantilla-pdf", nil)
		servidor.Close()
		exigirStatus(t, err, http.StatusBadGateway)
	}
	_, err := NuevoClientePlantillas("").Renderizar("plantilla-pdf", nil)
	exigirStatus(t, err, http.StatusInternalServerError)
}
