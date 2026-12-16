package iniciativaProyectoInversionHelper

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

// userinfoDePrueba imita el userinfo del servidor de autenticación: responde el cuerpo de cada token
// conocido y 401 a los demás, y cuenta las consultas.
func userinfoDePrueba(t *testing.T, cuerpos map[string]string) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	consultas := &atomic.Int32{}
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		consultas.Add(1)
		cuerpo, existe := cuerpos[r.Header.Get("Authorization")]
		if !existe {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(cuerpo))
	}))
	t.Cleanup(servidor.Close)
	return servidor, consultas
}

func sesionesDePrueba(t *testing.T, cuerpos map[string]string, usuarios map[string]UsuarioSistema) (*Sesiones, *atomic.Int32, *rolesFalsos) {
	t.Helper()
	servidor, consultas := userinfoDePrueba(t, cuerpos)
	roles := &rolesFalsos{usuarios: usuarios}
	return NuevasSesiones(NuevoClienteInfoUsuario(servidor.URL), roles, time.Minute), consultas, roles
}

// El actor sale del token: el documento lo da autenticacion_mid y los roles son los del token más
// los de autenticacion_mid, sin repetir y sin los internos.
func TestElActorSaleDelToken(t *testing.T) {
	sesiones, _, _ := sesionesDePrueba(t,
		map[string]string{"Bearer token-oap": `{"sub":"oap","email":"oap@udistrital.edu.co","role":["Internal/everyone","PLANEACION"]}`},
		map[string]UsuarioSistema{"oap@udistrital.edu.co": {Documento: " 1001 ", Roles: []string{"PLANEACION", "ASISTENTE_PLANEACION", "Application/planeacion"}}},
	)

	actor, err := sesiones.ActorDe("Bearer token-oap")

	if err != nil {
		t.Fatal(err)
	}
	if esperado := (Actor{Usuario: "1001", Roles: []string{"PLANEACION", "ASISTENTE_PLANEACION"}}); !reflect.DeepEqual(actor, esperado) {
		t.Fatalf("actor = %+v, se esperaba %+v", actor, esperado)
	}
}

// El claim role puede llegar como texto separado por comas, y si falta el correo se usa el sub
// cuando es un correo.
func TestElUserinfoSeLeeConRolesEnTextoYCorreoEnElSub(t *testing.T) {
	sesiones, _, _ := sesionesDePrueba(t,
		map[string]string{"Bearer token-jefe": `{"sub":"jefe@udistrital.edu.co","role":"JEFE_DEPENDENCIA,Internal/everyone"}`},
		map[string]UsuarioSistema{"jefe@udistrital.edu.co": {Documento: "2002"}},
	)

	actor, err := sesiones.ActorDe("bearer  token-jefe")

	if err != nil || actor.Usuario != "2002" || !reflect.DeepEqual(actor.Roles, []string{"JEFE_DEPENDENCIA"}) {
		t.Fatalf("actor = %+v, err = %v", actor, err)
	}
}

// Sin token, con otro esquema o con un token que el servidor rechaza, la solicitud no pasa (401).
func TestSinTokenValidoRespondeNoAutenticado(t *testing.T) {
	sesiones, consultas, _ := sesionesDePrueba(t, map[string]string{}, map[string]UsuarioSistema{})
	for _, autorizacion := range []string{"", "Bearer", "Basic dXN1YXJpbzpjbGF2ZQ==", "Bearer a b", "Bearer vencido"} {
		_, err := sesiones.ActorDe(autorizacion)
		exigirStatus(t, err, http.StatusUnauthorized)
	}
	if n := consultas.Load(); n != 1 {
		t.Fatalf("solo el token con la forma correcta llega al servidor de autenticación: %d consultas", n)
	}
}

// Un token válido de alguien sin documento o sin roles en el sistema no actúa (403).
func TestSinDocumentoORolesEnElSistemaRespondeProhibido(t *testing.T) {
	sesiones, _, _ := sesionesDePrueba(t,
		map[string]string{
			"Bearer sin-documento": `{"email":"nuevo@udistrital.edu.co","role":["PLANEACION"]}`,
			"Bearer sin-roles":     `{"email":"visitante@udistrital.edu.co","role":["Internal/everyone"]}`,
		},
		map[string]UsuarioSistema{
			"nuevo@udistrital.edu.co":     {Roles: []string{"PLANEACION"}},
			"visitante@udistrital.edu.co": {Documento: "3003"},
		},
	)
	for _, token := range []string{"Bearer sin-documento", "Bearer sin-roles"} {
		_, err := sesiones.ActorDe(token)
		exigirStatus(t, err, http.StatusForbidden)
	}
}

// Si autenticacion_mid falla, la solicitud responde su error y no queda nada en memoria.
func TestUnaFallaDeAutenticacionMidNoSeGuarda(t *testing.T) {
	sesiones, consultas, roles := sesionesDePrueba(t,
		map[string]string{"Bearer token": `{"email":"caido@udistrital.edu.co","role":["PLANEACION"]}`},
		map[string]UsuarioSistema{},
	)
	for i := 0; i < 2; i++ {
		_, err := sesiones.ActorDe("Bearer token")
		exigirStatus(t, err, http.StatusBadGateway)
	}
	if consultas.Load() != 2 || roles.consultas.Load() != 2 {
		t.Fatalf("cada intento vuelve a consultar: userinfo %d, autenticacion_mid %d", consultas.Load(), roles.consultas.Load())
	}
}

// El actor de cada token se guarda en memoria hasta que vence; después se vuelve a consultar.
func TestElActorDeCadaTokenSeGuardaMientrasNoVence(t *testing.T) {
	sesiones, consultas, roles := sesionesDePrueba(t,
		map[string]string{"Bearer token-oap": `{"email":"oap@udistrital.edu.co","role":["PLANEACION"]}`},
		map[string]UsuarioSistema{"oap@udistrital.edu.co": {Documento: "1001"}},
	)
	ahora := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	sesiones.ahora = func() time.Time { return ahora }

	for i := 0; i < 3; i++ {
		if _, err := sesiones.ActorDe("Bearer token-oap"); err != nil {
			t.Fatal(err)
		}
	}
	if consultas.Load() != 1 || roles.consultas.Load() != 1 {
		t.Fatalf("mientras no vence se consulta una vez: userinfo %d, autenticacion_mid %d", consultas.Load(), roles.consultas.Load())
	}

	ahora = ahora.Add(time.Minute)
	if _, err := sesiones.ActorDe("Bearer token-oap"); err != nil {
		t.Fatal(err)
	}
	if consultas.Load() != 2 || roles.consultas.Load() != 2 {
		t.Fatalf("al vencer se vuelve a consultar: userinfo %d, autenticacion_mid %d", consultas.Load(), roles.consultas.Load())
	}
}

// Si el servidor de autenticación falla, la solicitud responde 502, no 401: la sesión puede estar bien.
func TestUnaFallaDelServidorDeAutenticacionNoCierraLaSesion(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer servidor.Close()
	sesiones := NuevasSesiones(NuevoClienteInfoUsuario(servidor.URL), &rolesFalsos{}, time.Minute)

	_, err := sesiones.ActorDe("Bearer token")

	exigirStatus(t, err, http.StatusBadGateway)
}

// Cada usuario consulta solo sus propias unidades.
func TestCadaUsuarioConsultaSoloSusUnidades(t *testing.T) {
	servicio, _ := nuevoServicioDePrueba(t)

	_, err := servicio.UnidadesDe(documentoJefe, formulador())

	exigirStatus(t, err, http.StatusForbidden)
}
