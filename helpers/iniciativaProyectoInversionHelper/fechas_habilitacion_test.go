package iniciativaProyectoInversionHelper

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"
)

var (
	unidadRectoria   = UnidadInteres{ID: "7", Nombre: "RECTORIA"}
	unidadIngenieria = UnidadInteres{ID: "14", Nombre: "FACULTAD DE INGENIERIA"}
	unidadCiencias   = UnidadInteres{ID: "21", Nombre: "FACULTAD DE CIENCIAS Y EDUCACION"}
	unidadI3         = UnidadInteres{ID: "209", Nombre: "INSTITUTO DE INVESTIGACIÓN E INNOVACIÓN EN INGENERÍA -I3+"}
)

// periodoDePrueba arma un registro activo como lo devuelve el crud: fechas a medianoche UTC y
// unidades_interes como texto JSON.
func periodoDePrueba(id, inicio, fin string, unidades ...UnidadInteres) PeriodoFormulacion {
	return PeriodoFormulacion{
		ID:                id,
		TipoSeguimientoID: tipoSeguimientoDePrueba,
		FechaInicio:       inicio + "T00:00:00.000Z",
		FechaFin:          fin + "T00:00:00.000Z",
		UnidadesInteres:   textoUnidades(unidades),
		PlanesInteres:     "[]",
		Activo:            true,
		FechaCreacion:     "2026-11-01T15:00:00.000Z",
	}
}

// conVigencia le pone al registro el periodo_id (la vigencia) indicado.
func conVigencia(periodo PeriodoFormulacion, periodoID string) PeriodoFormulacion {
	periodo.PeriodoID = periodoID
	return periodo
}

// enBogota devuelve la hora indicada del día en Bogotá.
func enBogota(dia string, hora, minuto int) time.Time {
	fecha, err := time.ParseInLocation("2006-01-02", dia, zonaBogota)
	if err != nil {
		panic(err)
	}
	return fecha.Add(time.Duration(hora)*time.Hour + time.Duration(minuto)*time.Minute)
}

func instante(valor string) time.Time {
	t, err := time.Parse(time.RFC3339, valor)
	if err != nil {
		panic(err)
	}
	return t
}

// idsDe decodifica unidades_interes y devuelve sus Ids. Falla si una unidad tiene algo más que Id y
// Nombre o si el Id no se escribió como número.
func idsDe(t *testing.T, periodo PeriodoFormulacion) []int {
	t.Helper()
	var unidades []map[string]interface{}
	if err := json.Unmarshal([]byte(periodo.UnidadesInteres), &unidades); err != nil {
		t.Fatalf("unidades_interes inválido: %v", err)
	}
	ids := []int{}
	for _, unidad := range unidades {
		id, esNumero := unidad["Id"].(float64)
		if len(unidad) != 2 || unidad["Nombre"] == nil || !esNumero {
			t.Fatalf("cada unidad debe tener solo Id (número) y Nombre: %v", unidad)
		}
		ids = append(ids, int(id))
	}
	return ids
}

func TestUnidadHabilitada(t *testing.T) {
	casos := []struct {
		nombre string
		// periodos va del más reciente al más antiguo, como los entrega el crud.
		periodos         []PeriodoFormulacion
		dependenciaID    string
		hoy              time.Time
		quiereHabilitada bool
	}{
		{
			nombre: "la unidad está en el segundo registro con fechas vigentes",
			periodos: []PeriodoFormulacion{
				periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadRectoria),
				periodoDePrueba("B", "2026-11-20", "2026-12-10", unidadIngenieria),
			},
			dependenciaID: "14", hoy: enBogota("2026-11-25", 10, 0),
			quiereHabilitada: true,
		},
		{
			nombre: "un registro vencido más antiguo con la unidad no la bloquea",
			periodos: []PeriodoFormulacion{
				periodoDePrueba("B", "2026-11-20", "2026-12-10", unidadIngenieria),
				periodoDePrueba("viejo", "2025-11-01", "2025-11-30", unidadRectoria, unidadIngenieria),
			},
			dependenciaID: "14", hoy: enBogota("2026-11-25", 10, 0),
			quiereHabilitada: true,
		},
		{
			nombre: "rige el registro más reciente aunque uno más antiguo cubra hoy",
			periodos: []PeriodoFormulacion{
				periodoDePrueba("cierre", "2026-11-10", "2026-11-14", unidadRectoria, unidadIngenieria),
				periodoDePrueba("apertura", "2026-11-17", "2026-11-30", unidadRectoria, unidadIngenieria),
			},
			dependenciaID: "14", hoy: enBogota("2026-11-24", 10, 0),
			quiereHabilitada: false,
		},
		{
			nombre: "un registro vencido que no tiene la unidad no la bloquea",
			periodos: []PeriodoFormulacion{
				periodoDePrueba("viejo", "2025-11-01", "2025-11-30", unidadRectoria),
				periodoDePrueba("B", "2026-11-20", "2026-12-10", unidadIngenieria),
			},
			dependenciaID: "14", hoy: enBogota("2026-11-25", 10, 0),
			quiereHabilitada: true,
		},
		{
			nombre: "la unidad solo está en un registro vencido",
			periodos: []PeriodoFormulacion{
				periodoDePrueba("A", "2026-11-01", "2026-11-15", unidadIngenieria),
				periodoDePrueba("B", "2026-11-20", "2026-12-10", unidadRectoria),
			},
			dependenciaID: "14", hoy: enBogota("2026-11-25", 10, 0),
			quiereHabilitada: false,
		},
		{
			nombre:        "la unidad no está en ningún registro",
			periodos:      []PeriodoFormulacion{periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadRectoria, unidadCiencias)},
			dependenciaID: "14", hoy: enBogota("2026-11-25", 10, 0),
			quiereHabilitada: false,
		},
		{
			nombre:        "hoy es el día de inicio",
			periodos:      []PeriodoFormulacion{periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadIngenieria)},
			dependenciaID: "14", hoy: enBogota("2026-11-10", 0, 0),
			quiereHabilitada: true,
		},
		{
			nombre:        "hoy es el día de fin, de noche en Bogotá (ya es el día siguiente en UTC)",
			periodos:      []PeriodoFormulacion{periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadIngenieria)},
			dependenciaID: "14", hoy: enBogota("2026-11-30", 23, 30),
			quiereHabilitada: true,
		},
		{
			nombre:        "el día anterior al inicio",
			periodos:      []PeriodoFormulacion{periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadIngenieria)},
			dependenciaID: "14", hoy: enBogota("2026-11-09", 23, 59),
			quiereHabilitada: false,
		},
		{
			nombre:        "el día siguiente al fin",
			periodos:      []PeriodoFormulacion{periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadIngenieria)},
			dependenciaID: "14", hoy: enBogota("2026-12-01", 0, 0),
			quiereHabilitada: false,
		},
		{
			nombre: "sirve un registro guardado con vigencia que cubra hoy",
			periodos: []PeriodoFormulacion{
				conVigencia(periodoDePrueba("con vigencia", "2026-11-10", "2026-11-30", unidadIngenieria), "11"),
				periodoDePrueba("sin vigencia", "2026-11-10", "2026-11-30", unidadRectoria),
			},
			dependenciaID: "14", hoy: enBogota("2026-11-25", 10, 0),
			quiereHabilitada: true,
		},
		{
			nombre:        "la unidad 209, con caracteres especiales en el nombre",
			periodos:      []PeriodoFormulacion{periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadRectoria, unidadI3)},
			dependenciaID: "209", hoy: enBogota("2026-11-25", 10, 0),
			quiereHabilitada: true,
		},
		{
			nombre: "un Id guardado como texto se compara igual",
			periodos: []PeriodoFormulacion{func() PeriodoFormulacion {
				periodo := periodoDePrueba("A", "2026-11-10", "2026-11-30")
				periodo.UnidadesInteres = `[{"Id":"14","Nombre":"FACULTAD DE INGENIERIA"}]`
				return periodo
			}()},
			dependenciaID: "14", hoy: enBogota("2026-11-25", 10, 0),
			quiereHabilitada: true,
		},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			habilitada, err := unidadHabilitada(caso.periodos, caso.dependenciaID, caso.hoy)
			if err != nil {
				t.Fatalf("error inesperado: %v", err)
			}
			if habilitada != caso.quiereHabilitada {
				t.Fatalf("se esperaba habilitada=%v y llegó %v", caso.quiereHabilitada, habilitada)
			}
		})
	}
}

func TestUnidadHabilitadaFallaConDatosInvalidos(t *testing.T) {
	conIngenieria := textoUnidades([]UnidadInteres{unidadIngenieria})
	casos := []struct {
		nombre  string
		periodo PeriodoFormulacion
	}{
		{"unidades_interes no es JSON", PeriodoFormulacion{ID: "A", UnidadesInteres: "no es json", FechaInicio: "2026-11-10T00:00:00.000Z", FechaFin: "2026-11-30T00:00:00.000Z"}},
		{"sin unidades_interes", PeriodoFormulacion{ID: "A", FechaInicio: "2026-11-10T00:00:00.000Z", FechaFin: "2026-11-30T00:00:00.000Z"}},
		{"fecha_fin inválida", PeriodoFormulacion{ID: "A", UnidadesInteres: conIngenieria, FechaInicio: "2026-11-10T00:00:00.000Z", FechaFin: "x"}},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			if _, err := unidadHabilitada([]PeriodoFormulacion{caso.periodo}, "14", enBogota("2026-11-25", 10, 0)); err == nil {
				t.Fatal("se esperaba un error")
			}
		})
	}
}

func TestRepartirUnidades(t *testing.T) {
	// esperado describe un registro escrito: su _id (vacío para el que se crea), sus unidades y activo.
	type esperado struct {
		id     string
		ids    []int
		activo bool
	}
	unidades := func(lista ...UnidadInteres) []UnidadInteres { return lista }
	casos := []struct {
		nombre         string
		periodos       []PeriodoFormulacion
		seleccion      []UnidadInteres
		inicio, fin    string
		quiereActuales []esperado
		quiereCrear    *esperado
	}{
		{
			nombre:    "cerrar con un rango que ya pasó saca a las unidades del registro que las abría",
			periodos:  []PeriodoFormulacion{periodoDePrueba("A", "2026-11-17", "2026-11-30", unidadRectoria, unidadIngenieria)},
			seleccion: unidades(unidadRectoria, unidadIngenieria),
			inicio:    "2026-11-10T00:00:00.000Z", fin: "2026-11-14T00:00:00.000Z",
			quiereActuales: []esperado{{"A", []int{}, false}},
			quiereCrear:    &esperado{"", []int{7, 14}, true},
		},
		{
			nombre:    "un registro guardado con vigencia y el mismo rango es el destino",
			periodos:  []PeriodoFormulacion{conVigencia(periodoDePrueba("A", "2026-11-20", "2026-12-10", unidadRectoria), "11")},
			seleccion: unidades(unidadIngenieria),
			inicio:    "2026-11-20T00:00:00.000Z", fin: "2026-12-10T00:00:00.000Z",
			quiereActuales: []esperado{{"A", []int{7, 14}, true}},
		},
		{
			nombre:    "ejemplo A y B: Ingeniería cambia de rango",
			periodos:  []PeriodoFormulacion{periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadRectoria, unidadIngenieria)},
			seleccion: unidades(unidadIngenieria),
			inicio:    "2026-11-20T00:00:00.000Z", fin: "2026-12-10T00:00:00.000Z",
			quiereActuales: []esperado{{"A", []int{7}, true}},
			quiereCrear:    &esperado{"", []int{14}, true},
		},
		{
			nombre: "la selección está repartida en dos registros y se quita de los dos",
			periodos: []PeriodoFormulacion{
				periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadRectoria, unidadIngenieria),
				periodoDePrueba("C", "2026-12-01", "2026-12-15", unidadCiencias, unidadI3),
			},
			seleccion: unidades(unidadIngenieria, unidadI3),
			inicio:    "2026-11-20T00:00:00.000Z", fin: "2026-12-10T00:00:00.000Z",
			quiereActuales: []esperado{{"A", []int{7}, true}, {"C", []int{21}, true}},
			quiereCrear:    &esperado{"", []int{14, 209}, true},
		},
		{
			nombre:    "el registro que queda vacío se inactiva",
			periodos:  []PeriodoFormulacion{periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadIngenieria)},
			seleccion: unidades(unidadIngenieria),
			inicio:    "2026-11-20T00:00:00.000Z", fin: "2026-12-10T00:00:00.000Z",
			quiereActuales: []esperado{{"A", []int{}, false}},
			quiereCrear:    &esperado{"", []int{14}, true},
		},
		{
			nombre: "ya existe un registro con las mismas fechas: se agregan ahí sin repetir",
			periodos: []PeriodoFormulacion{
				periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadRectoria, unidadIngenieria),
				periodoDePrueba("B", "2026-11-20", "2026-12-10", unidadCiencias),
			},
			seleccion: unidades(unidadIngenieria, unidadCiencias),
			inicio:    "2026-11-20T00:00:00.000Z", fin: "2026-12-10T00:00:00.000Z",
			quiereActuales: []esperado{{"B", []int{21, 14}, true}, {"A", []int{7}, true}},
		},
		{
			nombre:    "el destino se compara por día aunque el cliente envíe otra hora",
			periodos:  []PeriodoFormulacion{periodoDePrueba("B", "2026-11-20", "2026-12-10", unidadCiencias)},
			seleccion: unidades(unidadIngenieria),
			inicio:    "2026-11-20T05:00:00.000Z", fin: "2026-12-10T05:00:00.000Z",
			quiereActuales: []esperado{{"B", []int{21, 14}, true}},
		},
		{
			nombre:    "si la selección ya está solo en su destino no se escribe nada",
			periodos:  []PeriodoFormulacion{periodoDePrueba("B", "2026-11-20", "2026-12-10", unidadIngenieria, unidadCiencias)},
			seleccion: unidades(unidadIngenieria),
			inicio:    "2026-11-20T00:00:00.000Z", fin: "2026-12-10T00:00:00.000Z",
		},
		{
			nombre:    "no hay registros: se crea uno",
			seleccion: unidades(unidadRectoria, unidadIngenieria),
			inicio:    "2026-11-10T00:00:00.000Z", fin: "2026-11-30T00:00:00.000Z",
			quiereCrear: &esperado{"", []int{7, 14}, true},
		},
		{
			nombre:    "la unidad 209 se encuentra aunque su nombre tenga +",
			periodos:  []PeriodoFormulacion{periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadI3, unidadRectoria)},
			seleccion: unidades(unidadI3),
			inicio:    "2026-11-20T00:00:00.000Z", fin: "2026-12-10T00:00:00.000Z",
			quiereActuales: []esperado{{"A", []int{7}, true}},
			quiereCrear:    &esperado{"", []int{209}, true},
		},
		{
			nombre:    "la unidad 209 no se duplica en su destino",
			periodos:  []PeriodoFormulacion{periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadI3, unidadRectoria)},
			seleccion: unidades(unidadI3),
			inicio:    "2026-11-10T00:00:00.000Z", fin: "2026-11-30T00:00:00.000Z",
		},
		{
			nombre:    "Ids repetidos en un registro se quitan todos",
			periodos:  []PeriodoFormulacion{periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadIngenieria, unidadIngenieria, unidadRectoria)},
			seleccion: unidades(unidadIngenieria),
			inicio:    "2026-11-20T00:00:00.000Z", fin: "2026-12-10T00:00:00.000Z",
			quiereActuales: []esperado{{"A", []int{7}, true}},
			quiereCrear:    &esperado{"", []int{14}, true},
		},
		{
			nombre:    "Ids repetidos en el destino quedan una sola vez",
			periodos:  []PeriodoFormulacion{periodoDePrueba("B", "2026-11-20", "2026-12-10", unidadIngenieria, unidadIngenieria)},
			seleccion: unidades(unidadCiencias),
			inicio:    "2026-11-20T00:00:00.000Z", fin: "2026-12-10T00:00:00.000Z",
			quiereActuales: []esperado{{"B", []int{14, 21}, true}},
		},
		{
			nombre:    "Ids repetidos en la selección se guardan una sola vez",
			seleccion: unidades(unidadIngenieria, unidadIngenieria),
			inicio:    "2026-11-20T00:00:00.000Z", fin: "2026-12-10T00:00:00.000Z",
			quiereCrear: &esperado{"", []int{14}, true},
		},
	}

	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			inicio, fin := instante(caso.inicio), instante(caso.fin)
			actualizar, crear, err := repartirUnidades(caso.periodos, caso.seleccion, inicio, fin)
			if err != nil {
				t.Fatal(err)
			}

			if len(actualizar) != len(caso.quiereActuales) {
				t.Fatalf("se esperaban %d registros para actualizar y llegaron %d: %+v", len(caso.quiereActuales), len(actualizar), actualizar)
			}
			for i, quiere := range caso.quiereActuales {
				periodo := actualizar[i]
				if periodo.ID != quiere.id {
					t.Fatalf("actualizar[%d]: se esperaba el registro %s y llegó %s", i, quiere.id, periodo.ID)
				}
				if ids := idsDe(t, periodo); !reflect.DeepEqual(ids, quiere.ids) {
					t.Fatalf("registro %s: se esperaban las unidades %v y llegaron %v", quiere.id, quiere.ids, ids)
				}
				if periodo.Activo != quiere.activo {
					t.Fatalf("registro %s: se esperaba activo=%v y llegó %v", quiere.id, quiere.activo, periodo.Activo)
				}
				if periodo.FechaCreacion == "" || periodo.TipoSeguimientoID == "" || periodo.PeriodoID != caso.periodos[indiceDe(caso.periodos, periodo.ID)].PeriodoID {
					t.Fatalf("registro %s: el PUT debe llevar el registro completo: %+v", quiere.id, periodo)
				}
			}

			if caso.quiereCrear == nil {
				if crear != nil {
					t.Fatalf("no se esperaba crear un registro y llegó %+v", crear)
				}
				return
			}
			if crear == nil {
				t.Fatal("se esperaba crear un registro")
			}
			if ids := idsDe(t, *crear); !reflect.DeepEqual(ids, caso.quiereCrear.ids) {
				t.Fatalf("registro nuevo: se esperaban las unidades %v y llegaron %v", caso.quiereCrear.ids, ids)
			}
			if !crear.Activo || crear.PlanesInteres != "[]" || crear.PeriodoID != "" {
				t.Fatalf("registro nuevo: se esperaba activo, planes_interes=[] y sin vigencia: %+v", crear)
			}
			if !instante(crear.FechaInicio).Equal(inicio) || !instante(crear.FechaFin).Equal(fin) {
				t.Fatalf("registro nuevo: las fechas deben ser las enviadas: %+v", crear)
			}
		})
	}
}

func indiceDe(periodos []PeriodoFormulacion, id string) int {
	for i, periodo := range periodos {
		if periodo.ID == id {
			return i
		}
	}
	return -1
}

func TestRepartirUnidadesNoModificaLosRegistrosRecibidos(t *testing.T) {
	periodos := []PeriodoFormulacion{
		periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadRectoria, unidadIngenieria),
		periodoDePrueba("B", "2026-11-20", "2026-12-10", unidadCiencias),
	}
	antes := append([]PeriodoFormulacion(nil), periodos...)

	if _, _, err := repartirUnidades(periodos, []UnidadInteres{unidadIngenieria}, instante("2026-11-20T00:00:00.000Z"), instante("2026-12-10T00:00:00.000Z")); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(periodos, antes) {
		t.Fatalf("los registros recibidos cambiaron:\nantes:   %+v\ndespués: %+v", antes, periodos)
	}
}

func TestRepartirUnidadesFallaConUnRegistroMalFormado(t *testing.T) {
	roto := PeriodoFormulacion{ID: "roto", UnidadesInteres: "no es json", FechaInicio: "2026-11-10T00:00:00.000Z", FechaFin: "2026-11-30T00:00:00.000Z", Activo: true}
	if _, _, err := repartirUnidades([]PeriodoFormulacion{roto}, []UnidadInteres{unidadIngenieria}, instante("2026-11-20T00:00:00.000Z"), instante("2026-12-10T00:00:00.000Z")); err == nil {
		t.Fatal("se esperaba un error")
	}
}

func TestEjemploAyBQuedaCadaUnidadEnUnSoloRegistro(t *testing.T) {
	// 1. Rectoría e Ingeniería del 10 al 30 de noviembre: se crea A.
	_, crearA, _ := repartirUnidades(nil, []UnidadInteres{unidadRectoria, unidadIngenieria}, instante("2026-11-10T00:00:00.000Z"), instante("2026-11-30T00:00:00.000Z"))
	crearA.ID = "A"

	// 2. Ingeniería pasa al 20 de noviembre-10 de diciembre: A se queda con Rectoría y se crea B.
	actualizar, crearB, _ := repartirUnidades([]PeriodoFormulacion{*crearA}, []UnidadInteres{unidadIngenieria}, instante("2026-11-20T00:00:00.000Z"), instante("2026-12-10T00:00:00.000Z"))
	if len(actualizar) != 1 || crearB == nil {
		t.Fatalf("se esperaba actualizar A y crear B: %+v %+v", actualizar, crearB)
	}
	crearB.ID = "B"
	periodos := []PeriodoFormulacion{actualizar[0], *crearB}

	// 3. El 25 de noviembre las dos unidades están habilitadas, cada una por su registro.
	for _, dependencia := range []string{"7", "14"} {
		habilitada, err := unidadHabilitada(periodos, dependencia, enBogota("2026-11-25", 10, 0))
		if err != nil || !habilitada {
			t.Fatalf("la unidad %s debería estar habilitada: habilitada=%v err=%v", dependencia, habilitada, err)
		}
	}
	// El 5 de diciembre solo Ingeniería sigue habilitada.
	if habilitada, _ := unidadHabilitada(periodos, "7", enBogota("2026-12-05", 10, 0)); habilitada {
		t.Fatal("Rectoría no debería estar habilitada el 5 de diciembre")
	}
	if habilitada, _ := unidadHabilitada(periodos, "14", enBogota("2026-12-05", 10, 0)); !habilitada {
		t.Fatal("Ingeniería debería estar habilitada el 5 de diciembre")
	}
}

// solicitudFechas habilita del día inicio al día fin las unidades indicadas.
func solicitudFechas(inicio, fin string, unidades ...UnidadInteres) SolicitudFechasFormulacion {
	return SolicitudFechasFormulacion{Actor: oap(), FechaInicio: inicio + "T05:00:00.000Z", FechaFin: fin + "T05:00:00.000Z", Unidades: unidades}
}

// Vale lo último que se guarda, sea para abrir o para cerrar.
func TestValeLoUltimoQueSeGuarda(t *testing.T) {
	servicio, repo := nuevoServicioDePrueba(t)
	repo.periodos = nil
	hoy := enBogota("2026-11-24", 10, 0)
	exigir := func(paso string, quiere bool) {
		t.Helper()
		periodos, err := repo.PeriodosActivos(tipoSeguimientoDePrueba)
		if err != nil {
			t.Fatal(err)
		}
		for _, dependencia := range []string{"7", "14"} {
			habilitada, err := unidadHabilitada(periodos, dependencia, hoy)
			if err != nil || habilitada != quiere {
				t.Fatalf("%s: la unidad %s quedó habilitada=%v (err=%v) y se esperaba %v", paso, dependencia, habilitada, err, quiere)
			}
		}
	}
	habilitar := func(inicio, fin string) {
		t.Helper()
		if _, err := servicio.HabilitarFechas(solicitudFechas(inicio, fin, unidadRectoria, unidadIngenieria)); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Rectoría e Ingeniería se abren del 17 al 30 de noviembre.
	habilitar("2026-11-17", "2026-11-30")
	exigir("abrir", true)

	// 2. Se cierran con un rango que ya pasó: salen del registro que las abría.
	habilitar("2026-11-10", "2026-11-14")
	if activos, _ := repo.PeriodosActivos(tipoSeguimientoDePrueba); len(activos) != 1 || !instante(activos[0].FechaFin).Equal(instante("2026-11-14T05:00:00.000Z")) {
		t.Fatalf("solo debe quedar activo el registro que las cierra: %+v", activos)
	}
	exigir("cerrar", false)

	// 3. Se vuelven a abrir.
	habilitar("2026-11-17", "2026-11-30")
	exigir("volver a abrir", true)
}

// Si dos personas guardan al mismo tiempo, las dos leen los mismos registros y la unidad queda en
// dos; rige el que se guardó de último.
func TestDosGuardadosAlMismoTiempoRigeElUltimo(t *testing.T) {
	for _, abrirDeUltimo := range []bool{false, true} {
		t.Run(fmt.Sprintf("abrir de último: %v", abrirDeUltimo), func(t *testing.T) {
			_, repo := nuevoServicioDePrueba(t)
			repo.periodos = nil
			_, abrir, _ := repartirUnidades(nil, []UnidadInteres{unidadIngenieria}, instante("2026-11-17T00:00:00.000Z"), instante("2026-11-30T00:00:00.000Z"))
			_, cerrar, _ := repartirUnidades(nil, []UnidadInteres{unidadIngenieria}, instante("2026-11-10T00:00:00.000Z"), instante("2026-11-14T00:00:00.000Z"))
			orden := []*PeriodoFormulacion{cerrar, abrir}
			if !abrirDeUltimo {
				orden = []*PeriodoFormulacion{abrir, cerrar}
			}
			for _, periodo := range orden {
				repo.CrearPeriodo(*periodo)
			}
			periodos, _ := repo.PeriodosActivos(tipoSeguimientoDePrueba)
			if len(periodos) != 2 {
				t.Fatalf("la unidad debe haber quedado en dos registros: %+v", periodos)
			}

			habilitada, err := unidadHabilitada(periodos, "14", enBogota("2026-11-24", 10, 0))
			if err != nil || habilitada != abrirDeUltimo {
				t.Fatalf("habilitada=%v (err=%v) y se esperaba %v", habilitada, err, abrirDeUltimo)
			}
		})
	}
}

// Al habilitar, el registro nuevo lleva el tipo de seguimiento de iniciativas y quien lo guardó, y
// se escribe antes que los registros de los que salen las unidades.
func TestHabilitarFechasEscribeElRegistroNuevoPrimero(t *testing.T) {
	servicio, repo := nuevoServicioDePrueba(t)
	repo.periodos = []PeriodoFormulacion{periodoDePrueba("A", "2026-11-10", "2026-11-30", unidadRectoria, unidadIngenieria)}

	escritos, err := servicio.HabilitarFechas(solicitudFechas("2026-12-01", "2026-12-15", unidadIngenieria))
	if err != nil {
		t.Fatal(err)
	}
	if len(escritos) != 2 || escritos[0].ID == "A" || escritos[1].ID != "A" {
		t.Fatalf("se esperaba crear el registro nuevo y después actualizar A: %+v", escritos)
	}
	nuevo := escritos[0]
	if nuevo.TipoSeguimientoID != tipoSeguimientoDePrueba || nuevo.UsuarioModificacion != documentoOAP || !reflect.DeepEqual(idsDe(t, nuevo), []int{14}) {
		t.Fatalf("registro nuevo = %+v", nuevo)
	}
	if actualizado := escritos[1]; actualizado.UsuarioModificacion != documentoOAP || !reflect.DeepEqual(idsDe(t, actualizado), []int{7}) {
		t.Fatalf("registro A = %+v", actualizado)
	}
}

func TestHabilitarFechasValidaLaSolicitud(t *testing.T) {
	casos := []struct {
		nombre    string
		solicitud SolicitudFechasFormulacion
	}{
		{"sin unidades", solicitudFechas("2026-12-01", "2026-12-15")},
		{"fecha inválida", SolicitudFechasFormulacion{Actor: oap(), FechaInicio: "mañana", FechaFin: "2026-12-15", Unidades: []UnidadInteres{unidadIngenieria}}},
		{"el inicio es posterior al fin", solicitudFechas("2026-12-15", "2026-12-01", unidadIngenieria)},
		{"el Id de la unidad no es un número", solicitudFechas("2026-12-01", "2026-12-15", UnidadInteres{ID: "14,activo:false", Nombre: "X"})},
	}
	for _, caso := range casos {
		t.Run(caso.nombre, func(t *testing.T) {
			servicio, repo := nuevoServicioDePrueba(t)
			antes := append([]PeriodoFormulacion(nil), repo.periodos...)
			_, err := servicio.HabilitarFechas(caso.solicitud)
			exigirStatus(t, err, http.StatusBadRequest)
			if !reflect.DeepEqual(repo.periodos, antes) {
				t.Fatalf("no debió escribirse nada: %+v", repo.periodos)
			}
		})
	}
}

// Las fechas las habilita la OAP, con cualquiera de los roles de su carril; a los demás se les
// responde 403 sin escribir nada.
func TestSoloLaOAPHabilitaFechas(t *testing.T) {
	asistenteOAP := Actor{Usuario: documentoOAP, Roles: []string{RolAsistentePlaneacion}}
	for nombre, caso := range map[string]struct {
		actor  Actor
		status int
	}{
		"PLANEACION":           {oap(), 0},
		"ASISTENTE_PLANEACION": {asistenteOAP, 0},
		"Jefe de unidad":       {jefe(), http.StatusForbidden},
		"formulador":           {formulador(), http.StatusForbidden},
	} {
		t.Run(nombre, func(t *testing.T) {
			servicio, repo := nuevoServicioDePrueba(t)
			antes := append([]PeriodoFormulacion(nil), repo.periodos...)
			solicitud := solicitudFechas("2026-12-01", "2026-12-15", unidadIngenieria)
			solicitud.Actor = caso.actor

			_, err := servicio.HabilitarFechas(solicitud)

			if caso.status == 0 {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			exigirStatus(t, err, caso.status)
			if !reflect.DeepEqual(repo.periodos, antes) {
				t.Fatalf("no debió escribirse nada: %+v", repo.periodos)
			}
		})
	}
}

// La consulta por unidad trae las fechas del registro que la rige, el mismo que decide si la
// unidad formula hoy.
func TestFechasDeUnidad(t *testing.T) {
	servicio, repo := nuevoServicioDePrueba(t)
	repo.periodos = []PeriodoFormulacion{
		periodoDePrueba("cierre", "2026-11-10", "2026-11-14", unidadIngenieria),
		periodoDePrueba("apertura", "2026-11-17", "2026-11-30", unidadRectoria, unidadIngenieria),
	}

	fechas, err := servicio.FechasDeUnidad("14")
	if err != nil || !fechas.Encontrado || fechas.FechaInicio != "2026-11-10T00:00:00.000Z" || fechas.FechaFin != "2026-11-14T00:00:00.000Z" {
		t.Fatalf("fechas = %+v, err = %v", fechas, err)
	}
	if fechas, err := servicio.FechasDeUnidad(" 7 "); err != nil || !fechas.Encontrado || fechas.FechaInicio != "2026-11-17T00:00:00.000Z" {
		t.Fatalf("fechas de Rectoría = %+v, err = %v", fechas, err)
	}
	if fechas, err := servicio.FechasDeUnidad("21"); err != nil || fechas.Encontrado {
		t.Fatalf("una unidad sin registro no tiene fechas: %+v, err = %v", fechas, err)
	}
	_, err = servicio.FechasDeUnidad("")
	exigirStatus(t, err, http.StatusBadRequest)

	repo.periodos = append([]PeriodoFormulacion{{ID: "roto", UnidadesInteres: "no es json", Activo: true}}, repo.periodos...)
	_, err = servicio.FechasDeUnidad("14")
	exigirStatus(t, err, http.StatusInternalServerError)
}
