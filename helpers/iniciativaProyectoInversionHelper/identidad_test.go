package iniciativaProyectoInversionHelper

import (
	"net/http"
	"reflect"
	"testing"
)

func duenoDePrueba(documento, correo, roles string) *DuenoToken {
	dueno := NuevoDuenoToken(documento, correo, roles)
	return &dueno
}

// El actor sale del usuario que validó el middleware: su documento y los roles del token, sin
// espacios, sin repetir y sin los internos.
func TestElActorSaleDelUsuarioValidado(t *testing.T) {
	actor, err := Identificar(duenoDePrueba(" 1001 ", "oap@udistrital.edu.co", "Internal/everyone, PLANEACION,ASISTENTE_PLANEACION,PLANEACION,Application/planeacion,"))

	if err != nil {
		t.Fatal(err)
	}
	if esperado := (Actor{Usuario: "1001", Roles: []string{"PLANEACION", "ASISTENTE_PLANEACION"}}); !reflect.DeepEqual(actor, esperado) {
		t.Fatalf("actor = %+v, se esperaba %+v", actor, esperado)
	}
}

// Sin usuario en el contexto (no hay token o no es válido) responde 401.
func TestSinUsuarioValidadoRespondeNoAutenticado(t *testing.T) {
	_, err := Identificar(nil)

	exigirStatus(t, err, http.StatusUnauthorized)
}

// Con un token válido, un usuario sin documento o sin roles del sistema no actúa (403).
func TestSinDocumentoORolesRespondeProhibido(t *testing.T) {
	for _, dueno := range []*DuenoToken{
		duenoDePrueba(" ", "nuevo@udistrital.edu.co", "PLANEACION"),
		duenoDePrueba("3003", "visitante@udistrital.edu.co", "Internal/everyone"),
		duenoDePrueba("3003", "visitante@udistrital.edu.co", ""),
	} {
		_, err := Identificar(dueno)
		exigirStatus(t, err, http.StatusForbidden)
	}
}

// Cada usuario consulta solo sus propias unidades.
func TestCadaUsuarioConsultaSoloSusUnidades(t *testing.T) {
	servicio, _ := nuevoServicioDePrueba(t)

	_, err := servicio.UnidadesDe(documentoJefe, formulador())

	exigirStatus(t, err, http.StatusForbidden)
}
