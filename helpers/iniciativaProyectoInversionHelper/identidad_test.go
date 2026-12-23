package iniciativaProyectoInversionHelper

import (
	"net/http"
	"reflect"
	"testing"
)

// servicioConRoles conecta un servicio con un autenticacion_mid falso, detrás de la caché de roles
// como en NuevoServicioPorDefecto.
func servicioConRoles(usuarios map[string]UsuarioSistema) (*Servicio, *rolesFalsos) {
	roles := &rolesFalsos{usuarios: usuarios}
	return &Servicio{roles: NuevaCacheRoles(roles, duracionCacheUnidades)}, roles
}

func duenoDePrueba(correo, roles string) *DuenoToken {
	dueno := NuevoDuenoToken(correo, roles)
	return &dueno
}

// El actor sale del usuario que validó el middleware: el documento lo da autenticacion_mid y los
// roles son los del token más los de autenticacion_mid, sin repetir y sin los internos.
func TestElActorSaleDelUsuarioValidado(t *testing.T) {
	servicio, _ := servicioConRoles(map[string]UsuarioSistema{
		"oap@udistrital.edu.co": {Documento: " 1001 ", Roles: []string{"PLANEACION", "ASISTENTE_PLANEACION", "Application/planeacion"}},
	})

	actor, err := servicio.Identificar(duenoDePrueba(" oap@udistrital.edu.co ", "Internal/everyone, PLANEACION,"))

	if err != nil {
		t.Fatal(err)
	}
	if esperado := (Actor{Usuario: "1001", Roles: []string{"PLANEACION", "ASISTENTE_PLANEACION"}}); !reflect.DeepEqual(actor, esperado) {
		t.Fatalf("actor = %+v, se esperaba %+v", actor, esperado)
	}
}

// Sin usuario en el contexto (no hay token o no es válido) responde 401 sin consultar autenticacion_mid.
func TestSinUsuarioValidadoRespondeNoAutenticado(t *testing.T) {
	servicio, roles := servicioConRoles(map[string]UsuarioSistema{})

	_, err := servicio.Identificar(nil)

	exigirStatus(t, err, http.StatusUnauthorized)
	if n := roles.consultas.Load(); n != 0 {
		t.Fatalf("sin usuario no se consulta autenticacion_mid: %d consultas", n)
	}
}

// Si el userinfo no trae email, el token es válido: responde 403, no 401, y no consulta autenticacion_mid.
func TestSinCorreoRespondeProhibido(t *testing.T) {
	servicio, roles := servicioConRoles(map[string]UsuarioSistema{})

	_, err := servicio.Identificar(duenoDePrueba(" ", "PLANEACION"))

	exigirStatus(t, err, http.StatusForbidden)
	if n := roles.consultas.Load(); n != 0 {
		t.Fatalf("sin correo no se consulta autenticacion_mid: %d consultas", n)
	}
}

// Un usuario sin documento o sin roles en el sistema no actúa (403).
func TestSinDocumentoORolesEnElSistemaRespondeProhibido(t *testing.T) {
	servicio, _ := servicioConRoles(map[string]UsuarioSistema{
		"nuevo@udistrital.edu.co":     {Roles: []string{"PLANEACION"}},
		"visitante@udistrital.edu.co": {Documento: "3003"},
	})
	for _, dueno := range []*DuenoToken{
		duenoDePrueba("nuevo@udistrital.edu.co", "PLANEACION"),
		duenoDePrueba("visitante@udistrital.edu.co", "Internal/everyone"),
	} {
		_, err := servicio.Identificar(dueno)
		exigirStatus(t, err, http.StatusForbidden)
	}
}

// Si autenticacion_mid falla, la solicitud responde su error y no queda nada en memoria; un acierto
// sí se guarda.
func TestUnaFallaDeAutenticacionMidNoSeGuarda(t *testing.T) {
	servicio, roles := servicioConRoles(map[string]UsuarioSistema{"oap@udistrital.edu.co": {Documento: "1001"}})
	for i := 0; i < 2; i++ {
		_, err := servicio.Identificar(duenoDePrueba("caido@udistrital.edu.co", "PLANEACION"))
		exigirStatus(t, err, http.StatusBadGateway)
	}
	if n := roles.consultas.Load(); n != 2 {
		t.Fatalf("cada intento fallido vuelve a consultar: %d consultas", n)
	}
	for i := 0; i < 2; i++ {
		if _, err := servicio.Identificar(duenoDePrueba("oap@udistrital.edu.co", "PLANEACION")); err != nil {
			t.Fatal(err)
		}
	}
	if n := roles.consultas.Load(); n != 3 {
		t.Fatalf("el acierto se consulta una vez: %d consultas", n)
	}
}

// Cada usuario consulta solo sus propias unidades.
func TestCadaUsuarioConsultaSoloSusUnidades(t *testing.T) {
	servicio, _ := nuevoServicioDePrueba(t)

	_, err := servicio.UnidadesDe(documentoJefe, formulador())

	exigirStatus(t, err, http.StatusForbidden)
}
