package iniciativaProyectoInversionHelper

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

// personasFalsas imita a Terceros: los correos de cada unidad y el de cada documento, y las
// dependencias de Planeación.
type personasFalsas struct {
	porUnidad  map[string][]string
	correos    map[string]string
	planeacion []string
	err        error
}

func (p *personasFalsas) CorreosDeUnidad(dependenciaID string) ([]string, error) {
	return p.porUnidad[dependenciaID], nil
}

func (p *personasFalsas) CorreoTercero(documento string) (string, error) {
	return p.correos[documento], p.err
}

func (p *personasFalsas) DependenciasPlaneacion() ([]string, error) {
	return p.planeacion, nil
}

// rolesFalsos imita a autenticacion_mid y cuenta las consultas, que llegan desde varias gorrutinas
// (conRolEn). Un correo que no está responde con error, como si autenticacion_mid fallara.
type rolesFalsos struct {
	usuarios  map[string]UsuarioSistema
	consultas atomic.Int32
}

func (r *rolesFalsos) UsuarioDe(correo string) (UsuarioSistema, error) {
	r.consultas.Add(1)
	usuario, existe := r.usuarios[correo]
	if !existe {
		return UsuarioSistema{}, errorServicio("autenticacion_mid no respondió")
	}
	return usuario, nil
}

// conDestinatariosDePrueba conecta el servicio con las personas de dep-1 y de Planeación:
//   - dep-1: el Jefe, el responsable, quien es Jefe y asistente de la OAP, alguien sin roles del
//     sistema, alguien cuyos roles no se pueden consultar y un Jefe con correo no institucional.
//   - Planeación, en dos dependencias: la OAP (en las dos), una Jefe que no es de la OAP y una
//     asistente de la OAP.
func conDestinatariosDePrueba(servicio *Servicio) *Servicio {
	servicio.personas = &personasFalsas{
		porUnidad: map[string][]string{
			"dep-1": {"jefe@udistrital.edu.co", "responsable@udistrital.edu.co", "jefeyoap@udistrital.edu.co", "sinroles@udistrital.edu.co", "caido@udistrital.edu.co", "jefe2@correo.com"},
			"oap-1": {"oap@udistrital.edu.co", "jefeoap@udistrital.edu.co"},
			"oap-2": {"asistenteoap@udistrital.edu.co", "oap@udistrital.edu.co"},
		},
		correos:    map[string]string{responsableDePrueba: "responsable@udistrital.edu.co"},
		planeacion: []string{"oap-1", "oap-2"},
	}
	servicio.roles = &rolesFalsos{usuarios: map[string]UsuarioSistema{
		"jefe@udistrital.edu.co":         {Documento: documentoJefe, Roles: []string{"Internal/everyone", RolJefeDependencia}},
		"responsable@udistrital.edu.co":  {Documento: responsableDePrueba, Roles: []string{RolAsistenteDependencia}},
		"jefeyoap@udistrital.edu.co":     {Documento: documentoJefeYOAP, Roles: []string{RolJefeDependencia, RolAsistentePlaneacion}},
		"sinroles@udistrital.edu.co":     {Documento: "70000001", Roles: []string{"Internal/everyone"}},
		"jefe2@correo.com":               {Documento: "70000002", Roles: []string{RolJefeDependencia}},
		"oap@udistrital.edu.co":          {Documento: documentoOAP, Roles: []string{RolPlaneacion}},
		"asistenteoap@udistrital.edu.co": {Documento: "70000003", Roles: []string{RolAsistentePlaneacion}},
		"jefeoap@udistrital.edu.co":      {Documento: "70000004", Roles: []string{RolJefeDependencia}},
	}}
	return servicio
}

func destinatariosDe(t *testing.T, servicio *Servicio, iniciativaID string) *Destinatarios {
	t.Helper()
	destinatarios, err := servicio.Destinatarios(iniciativaID, formulador())
	if err != nil {
		t.Fatal(err)
	}
	return destinatarios
}

func exigirDestinatarios(t *testing.T, estado string, obtenidos *Destinatarios, documentos, correos []string) {
	t.Helper()
	if !reflect.DeepEqual(obtenidos.Documentos, documentos) || !reflect.DeepEqual(obtenidos.Correos, correos) {
		t.Fatalf("%s: documentos = %v, correos = %v; se esperaba %v y %v", estado, obtenidos.Documentos, obtenidos.Correos, documentos, correos)
	}
}

// Cada estado se notifica a quien tiene el rol del carril que actúa: Por aprobar, los Jefes de la
// unidad; Por revisar OAP, la OAP de todas las dependencias de Planeación, una vez cada persona;
// los demás importantes, el responsable. Sin roles del carril, con roles que no se pudieron
// consultar o de otra unidad, no se recibe; el correo no institucional no se usa.
func TestLosDestinatariosSiguenElCarrilDeCadaEstado(t *testing.T) {
	servicio, _ := nuevoServicioDePrueba(t)
	conDestinatariosDePrueba(servicio)
	id := crearIniciativaDePrueba(t, servicio).ID
	vacio := []string{}
	responsable := []string{"responsable@udistrital.edu.co"}

	exigirDestinatarios(t, EstadoIniciativaSinFormular, destinatariosDe(t, servicio, id), vacio, vacio)
	formularTodo(t, servicio, id)
	exigirDestinatarios(t, EstadoIniciativaEnFormulacion, destinatariosDe(t, servicio, id), vacio, vacio)

	ejecutar(t, servicio, id, AccionEnviar, formulador())
	exigirDestinatarios(t, EstadoIniciativaPorAprobar, destinatariosDe(t, servicio, id),
		[]string{documentoJefe, documentoJefeYOAP, "70000002"}, []string{"jefe@udistrital.edu.co", "jefeyoap@udistrital.edu.co"})

	ejecutar(t, servicio, id, AccionAprobar, jefe())
	exigirDestinatarios(t, EstadoIniciativaPorRevisar, destinatariosDe(t, servicio, id),
		[]string{documentoOAP, "70000003"}, []string{"oap@udistrital.edu.co", "asistenteoap@udistrital.edu.co"})

	ejecutar(t, servicio, id, AccionIniciarRevision, oap())
	exigirDestinatarios(t, EstadoIniciativaEnRevision, destinatariosDe(t, servicio, id), []string{responsableDePrueba}, responsable)

	ejecutar(t, servicio, id, AccionRechazar, oap())
	exigirDestinatarios(t, EstadoIniciativaRechazada, destinatariosDe(t, servicio, id), []string{responsableDePrueba}, responsable)

	ejecutar(t, servicio, id, AccionRetractarRechazo, oap())
	exigirDestinatarios(t, EstadoIniciativaPorCorregir, destinatariosDe(t, servicio, id), []string{responsableDePrueba}, responsable)
}

// Solo pide los destinatarios quien puede consultar la iniciativa.
func TestLosDestinatariosSoloLosPideQuienConsultaLaIniciativa(t *testing.T) {
	servicio, _ := nuevoServicioDePrueba(t)
	conDestinatariosDePrueba(servicio)
	id := crearIniciativaDePrueba(t, servicio).ID
	ajeno := Actor{Usuario: "70000009", Roles: []string{RolJefeDependencia}}
	if _, err := servicio.Destinatarios(id, ajeno); err == nil || ComoErrorNegocio(err).Status != http.StatusForbidden {
		t.Fatalf("err = %v; se esperaba 403", err)
	}
}

// Si Terceros no da el correo del responsable, la notificación en el sistema le llega igual.
func TestElResponsableSinCorreoRecibeLaNotificacionEnElSistema(t *testing.T) {
	servicio, _ := nuevoServicioDePrueba(t)
	conDestinatariosDePrueba(servicio).personas.(*personasFalsas).err = errorServicio("Terceros no respondió")
	id := crearIniciativaDePrueba(t, servicio).ID
	llevarARevision(t, servicio, id)
	exigirDestinatarios(t, EstadoIniciativaEnRevision, destinatariosDe(t, servicio, id), []string{responsableDePrueba}, []string{})
}

// Los roles de cada usuario se guardan un tiempo; las fallas no.
func TestCacheRolesGuardaSoloLoQueResponde(t *testing.T) {
	fuente := &rolesFalsos{usuarios: map[string]UsuarioSistema{"jefe@udistrital.edu.co": {Documento: documentoJefe, Roles: []string{RolJefeDependencia}}}}
	cache := NuevaCacheRoles(fuente, time.Minute)
	ahora := time.Now()
	cache.ahora = func() time.Time { return ahora }
	for i := 0; i < 2; i++ {
		if _, err := cache.UsuarioDe("caido@udistrital.edu.co"); err == nil {
			t.Fatal("se esperaba la falla de un correo que no está")
		}
		if usuario, err := cache.UsuarioDe("jefe@udistrital.edu.co"); err != nil || usuario.Documento != documentoJefe {
			t.Fatalf("usuario = %+v, err = %v", usuario, err)
		}
	}
	if consultas := fuente.consultas.Load(); consultas != 3 {
		t.Fatalf("consultas = %d; se esperaban 3 (la falla dos veces, el Jefe una)", consultas)
	}
	ahora = ahora.Add(2 * time.Minute)
	cache.UsuarioDe("jefe@udistrital.edu.co")
	if consultas := fuente.consultas.Load(); consultas != 4 {
		t.Fatalf("consultas = %d; se esperaba otra al vencer", consultas)
	}
}

// CorreosDeUnidad pide a Terceros las vinculaciones activas de la dependencia y deja solo las de los
// cargos con unidad, con los ids que da Parametros, sin repetir.
func TestCorreosDeUnidadUsaLosCargosConUnidad(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/parametro" {
			w.Write([]byte(`{"Success":true,"Status":"200","Data":[{"Id":312,"CodigoAbreviacion":"JO"},{"Id":320,"CodigoAbreviacion":"AS_D"}]}`))
			return
		}
		if r.URL.Path != "/v1/vinculacion" || r.URL.Query().Get("query") != "Activo:true,DependenciaId:11" || r.URL.Query().Get("limit") != "0" {
			t.Errorf("consulta inesperada a Terceros: %s", r.URL.String())
		}
		w.Write([]byte(`[
			{"CargoId":312,"TerceroPrincipalId":{"Id":1,"UsuarioWSO2":"jefe@udistrital.edu.co"}},
			{"CargoId":999,"TerceroPrincipalId":{"Id":2,"UsuarioWSO2":"contratista@udistrital.edu.co"}},
			{"CargoId":320,"TerceroPrincipalId":{"Id":3,"UsuarioWSO2":" asistente@udistrital.edu.co "}},
			{"CargoId":300,"TerceroPrincipalId":{"Id":1,"UsuarioWSO2":"jefe@udistrital.edu.co"}},
			{"CargoId":319,"TerceroPrincipalId":{"Id":4,"UsuarioWSO2":""}},
			{}
		]`))
	}))
	defer servidor.Close()
	correos, err := NuevoClienteUnidades(servidor.URL+"/v1", servidor.URL, servidor.URL+"/v1").CorreosDeUnidad("11")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(correos, []string{"jefe@udistrital.edu.co", "asistente@udistrital.edu.co"}) {
		t.Fatalf("correos = %v", correos)
	}
}

// DependenciasPlaneacion lee el correo de la OAP del parámetro CORREO_OAP y devuelve todas las
// dependencias de Oikos con ese correo. Sin el parámetro, con un correo que no sirve para la
// consulta o sin dependencias con ese correo, responde error de configuración.
func TestDependenciasPlaneacionSonLasDelCorreoDeLaOAP(t *testing.T) {
	valor := `{\"Valor\":\" planeac@udistrital.edu.co \"}`
	dependencias := `[{"Id":11},{"Id":255}]`
	consultasOikos := 0
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/parametros/parametro_periodo":
			if r.URL.Query().Get("query") != "ParametroId.CodigoAbreviacion:CORREO_OAP,ParametroId.TipoParametroId.CodigoAbreviacion:P_SISGPLAN,Activo:true" {
				t.Errorf("consulta inesperada a Parametros: %s", r.URL.String())
			}
			w.Write([]byte(`{"Success":true,"Status":"200","Data":[{"Valor":"` + valor + `"}]}`))
		case "/oikos/dependencia":
			consultasOikos++
			if r.URL.Query().Get("query") != "CorreoElectronico:planeac@udistrital.edu.co" {
				t.Errorf("consulta inesperada a Oikos: %s", r.URL.String())
			}
			w.Write([]byte(dependencias))
		default:
			t.Errorf("ruta inesperada: %s", r.URL.Path)
		}
	}))
	defer servidor.Close()
	cliente := NuevoClienteUnidades("", servidor.URL+"/oikos", servidor.URL+"/parametros")

	ids, err := cliente.DependenciasPlaneacion()
	if err != nil || !reflect.DeepEqual(ids, []string{"11", "255"}) {
		t.Fatalf("ids = %v, err = %v", ids, err)
	}

	dependencias = `[{}]`
	if _, err := cliente.DependenciasPlaneacion(); ComoErrorNegocio(err).Status != http.StatusInternalServerError {
		t.Fatalf("sin dependencias con el correo: err = %v; se esperaba error de configuración", err)
	}
	antes := consultasOikos
	for _, invalido := range []string{"", `{\"Valor\":\"planeac@udistrital.edu.co,Id:1\"}`, "no es JSON"} {
		valor = invalido
		if _, err := cliente.DependenciasPlaneacion(); ComoErrorNegocio(err).Status != http.StatusInternalServerError || consultasOikos != antes {
			t.Fatalf("valor %q: err = %v, consultas a Oikos = %d; se esperaba error de configuración sin consultar Oikos", invalido, err, consultasOikos-antes)
		}
	}
}

// ClienteAutenticacion manda el correo a token/userRol y lee el documento y los roles.
func TestClienteAutenticacionLeeDocumentoYRoles(t *testing.T) {
	servidor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var cuerpo map[string]string
		if err := json.NewDecoder(r.Body).Decode(&cuerpo); err != nil || r.Method != http.MethodPost || r.URL.Path != "/v1/token/userRol" || cuerpo["user"] != "jefe@udistrital.edu.co" {
			t.Errorf("solicitud inesperada a autenticacion_mid: %s %s %v", r.Method, r.URL.Path, cuerpo)
		}
		w.Write([]byte(`{"documento":"79876543","email":"jefe@udistrital.edu.co","role":["Internal/everyone","JEFE_DEPENDENCIA"]}`))
	}))
	defer servidor.Close()
	usuario, err := NuevoClienteAutenticacion(servidor.URL + "/v1/").UsuarioDe("jefe@udistrital.edu.co")
	if err != nil {
		t.Fatal(err)
	}
	if usuario.Documento != documentoJefe || !reflect.DeepEqual(usuario.Roles, []string{"Internal/everyone", RolJefeDependencia}) {
		t.Fatalf("usuario = %+v", usuario)
	}
	if _, err := NuevoClienteAutenticacion("").UsuarioDe("jefe@udistrital.edu.co"); err == nil || ComoErrorNegocio(err).Status != http.StatusInternalServerError {
		t.Fatalf("sin host: err = %v; se esperaba error de configuración", err)
	}
}
