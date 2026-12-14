package iniciativaProyectoInversionHelper

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/astaxie/beego/logs"
)

// Quién recibe la notificación de que una iniciativa llegó a un estado. Se decide por rol, con los
// mismos carriles de permisos.go:
//
//   - Por aprobar: quienes tienen un rol del carril del Jefe en la unidad de la iniciativa.
//   - Por revisar OAP: quienes tienen un rol del carril de la OAP en alguna de las dependencias de
//     Planeación (FuentePersonas.DependenciasPlaneacion), sea cual sea la unidad de la iniciativa.
//   - En revisión OAP, Por corregir, Aprobado y Rechazada: el responsable, quien la creó.
//
// En los demás estados no se notifica. Ningún servicio lista los usuarios de un rol: los candidatos
// son las personas de la unidad (vinculaciones activas en Terceros con un cargo de
// codigosCargoConUnidad, la misma regla de las unidades de cada usuario) y de cada una se consultan
// sus roles en autenticacion_mid, por su correo.

// Destinatarios son quienes reciben la notificación: su documento, para la notificación en el
// sistema, y su correo institucional, para el correo.
type Destinatarios struct {
	Documentos []string `json:"documentos"`
	Correos    []string `json:"correos"`
}

// terminacionCorreoInstitucional: solo se escribe a los correos institucionales, como en Formulación.
const terminacionCorreoInstitucional = "@udistrital.edu.co"

// consultasRolesALaVez limita las consultas simultáneas a autenticacion_mid.
const consultasRolesALaVez = 8

// UsuarioSistema es lo que autenticacion_mid dice de un usuario: su documento y sus roles.
type UsuarioSistema struct {
	Documento string   `json:"documento"`
	Roles     []string `json:"role"`
}

// FuenteRolesUsuario da el documento y los roles de un usuario por su correo (la implementa
// ClienteAutenticacion).
type FuenteRolesUsuario interface {
	UsuarioDe(correo string) (UsuarioSistema, error)
}

// FuentePersonas da los correos de las personas de una unidad y el del responsable, y las
// dependencias de Planeación (la implementa ClienteUnidades).
type FuentePersonas interface {
	CorreosDeUnidad(dependenciaID string) ([]string, error)
	CorreoTercero(documento string) (string, error)
	DependenciasPlaneacion() ([]string, error)
}

// Destinatarios devuelve quiénes reciben la notificación de que la iniciativa llegó a su estado
// actual. La pide quien hizo el cambio, así que exige poder consultar la iniciativa (403 si no).
func (s *Servicio) Destinatarios(iniciativaID string, actor Actor) (*Destinatarios, error) {
	q, err := s.solicitante(actor)
	if err != nil {
		return nil, err
	}
	ctx, err := s.cargarIniciativa(iniciativaID)
	if err != nil {
		return nil, err
	}
	if err := exigirConsulta(q, ctx.plan); err != nil {
		return nil, err
	}
	switch ctx.estado.Codigo {
	case EstadoIniciativaPorAprobar:
		return s.conRolEn(&CarrilJefe, []string{ctx.plan.DependenciaID})
	case EstadoIniciativaPorRevisar:
		return s.conRolEnPlaneacion()
	case EstadoIniciativaEnRevision, EstadoIniciativaPorCorregir, EstadoIniciativaAprobada, EstadoIniciativaRechazada:
		return s.responsableDe(ctx.plan), nil
	}
	return &Destinatarios{Documentos: []string{}, Correos: []string{}}, nil
}

// conRolEnPlaneacion devuelve las personas de las dependencias de Planeación que tienen un rol del
// carril de la OAP.
func (s *Servicio) conRolEnPlaneacion() (*Destinatarios, error) {
	if s.personas == nil {
		return nil, errorConfiguracion("el servicio de iniciativas no tiene cliente de Terceros para las notificaciones")
	}
	dependencias, err := s.personas.DependenciasPlaneacion()
	if err != nil {
		return nil, err
	}
	return s.conRolEn(&CarrilOAP, dependencias)
}

// conRolEn devuelve las personas de las dependencias que tienen un rol del carril, sin repetir a
// quien esté en varias. Si no se pueden consultar los roles de una persona, queda por fuera y el
// motivo va al log.
func (s *Servicio) conRolEn(carril *Carril, dependencias []string) (*Destinatarios, error) {
	if s.personas == nil || s.roles == nil {
		return nil, errorConfiguracion("el servicio de iniciativas no tiene cliente de Terceros o de autenticacion_mid para las notificaciones")
	}
	correos := []string{}
	vistos := map[string]bool{}
	for _, dependencia := range dependencias {
		deLaDependencia, err := s.personas.CorreosDeUnidad(dependencia)
		if err != nil {
			return nil, err
		}
		for _, correo := range deLaDependencia {
			if !vistos[correo] {
				vistos[correo] = true
				correos = append(correos, correo)
			}
		}
	}
	usuarios := make([]*UsuarioSistema, len(correos))
	turnos := make(chan struct{}, consultasRolesALaVez)
	var espera sync.WaitGroup
	for i, correo := range correos {
		espera.Add(1)
		turnos <- struct{}{}
		go func(i int, correo string) {
			defer func() { <-turnos; espera.Done() }()
			usuario, err := s.roles.UsuarioDe(correo)
			if err != nil {
				logs.Warn("iniciativaProyectoInversion: sin roles para %s (dependencias %s), no se le notifica: %v", correo, strings.Join(dependencias, ", "), err)
				return
			}
			usuarios[i] = &usuario
		}(i, correo)
	}
	espera.Wait()
	destinatarios := &Destinatarios{Documentos: []string{}, Correos: []string{}}
	for i, usuario := range usuarios {
		if usuario == nil || carril.rolEn(usuario.Roles) == "" {
			continue
		}
		destinatarios.agregar(usuario.Documento, correos[i])
	}
	return destinatarios, nil
}

// responsableDe devuelve al responsable de la iniciativa. Si Terceros no da su correo, la
// notificación en el sistema le llega igual, sin correo, y el motivo va al log.
func (s *Servicio) responsableDe(plan *Plan) *Destinatarios {
	destinatarios := &Destinatarios{Documentos: []string{}, Correos: []string{}}
	documento := strings.TrimSpace(plan.Responsable)
	if documento == "" {
		logs.Warn("iniciativaProyectoInversion: la iniciativa %s no tiene responsable, no se notifica", plan.ID)
		return destinatarios
	}
	correo := ""
	if s.personas == nil {
		logs.Warn("iniciativaProyectoInversion: el servicio de iniciativas no tiene cliente de Terceros: el responsable de %s se notifica sin correo", plan.ID)
	} else if encontrado, err := s.personas.CorreoTercero(documento); err != nil {
		logs.Warn("iniciativaProyectoInversion: sin correo para el responsable de %s: %v", plan.ID, err)
	} else {
		correo = encontrado
	}
	destinatarios.agregar(documento, correo)
	return destinatarios
}

// agregar suma a la persona, sin repetir: su documento si lo tiene y su correo si es institucional.
func (d *Destinatarios) agregar(documento, correo string) {
	documento = strings.TrimSpace(documento)
	if documento != "" && !contiene(d.Documentos, documento) {
		d.Documentos = append(d.Documentos, documento)
	}
	correo = strings.TrimSpace(correo)
	if strings.HasSuffix(strings.ToLower(correo), terminacionCorreoInstitucional) && !contiene(d.Correos, correo) {
		d.Correos = append(d.Correos, correo)
	}
}

// ---------------------------------------------------------------------------
// Roles de los usuarios (autenticacion_mid)
// ---------------------------------------------------------------------------

// ClienteAutenticacion consulta en autenticacion_mid el documento y los roles de un usuario
// (POST token/userRol, lo mismo que hacen el inicio de sesión y Gestión de usuarios).
type ClienteAutenticacion struct {
	host string
	http *http.Client
}

// NuevoClienteAutenticacion crea el cliente. El host incluye el esquema y la versión, como los
// demás de conf/app.conf.
func NuevoClienteAutenticacion(host string) *ClienteAutenticacion {
	return &ClienteAutenticacion{host: strings.TrimSuffix(strings.TrimSpace(host), "/"), http: &http.Client{Timeout: 30 * time.Second}}
}

// UsuarioDe devuelve el documento y los roles del usuario con ese correo.
func (c *ClienteAutenticacion) UsuarioDe(correo string) (UsuarioSistema, error) {
	var usuario UsuarioSistema
	if c.host == "" {
		return usuario, errorConfiguracion("falta AutenticacionService (AUTENTICACION_MID_SERVICE) en conf/app.conf")
	}
	cuerpo, err := json.Marshal(map[string]string{"user": correo})
	if err != nil {
		return usuario, err
	}
	ruta := c.host + "/token/userRol"
	respuesta, err := c.http.Post(ruta, "application/json", bytes.NewReader(cuerpo))
	if err != nil {
		return usuario, errorServicio("no se pudo conectar con autenticacion_mid: %v", err)
	}
	defer respuesta.Body.Close()
	if respuesta.StatusCode != http.StatusOK {
		return usuario, errorServicio("autenticacion_mid respondió HTTP %d en %s", respuesta.StatusCode, ruta)
	}
	if err := json.NewDecoder(respuesta.Body).Decode(&usuario); err != nil {
		return usuario, errorServicio("respuesta inesperada de autenticacion_mid en %s: %v", ruta, err)
	}
	return usuario, nil
}

// CacheRoles guarda en memoria, por un tiempo, el documento y los roles de cada usuario: una
// notificación consulta a todas las personas de la unidad, y los roles no cambian a menudo. Las
// fallas no se guardan.
type CacheRoles struct {
	fuente   FuenteRolesUsuario
	duracion time.Duration
	ahora    func() time.Time

	mu       sync.Mutex
	usuarios map[string]rolesEnCache
}

type rolesEnCache struct {
	usuario UsuarioSistema
	vencen  time.Time
}

// NuevaCacheRoles envuelve la fuente con una caché de la duración indicada.
func NuevaCacheRoles(fuente FuenteRolesUsuario, duracion time.Duration) *CacheRoles {
	return &CacheRoles{fuente: fuente, duracion: duracion, ahora: time.Now, usuarios: map[string]rolesEnCache{}}
}

// UsuarioDe devuelve el usuario desde la caché o, si venció, desde la fuente.
func (c *CacheRoles) UsuarioDe(correo string) (UsuarioSistema, error) {
	clave := strings.ToLower(strings.TrimSpace(correo))
	c.mu.Lock()
	guardado, existe := c.usuarios[clave]
	c.mu.Unlock()
	if existe && c.ahora().Before(guardado.vencen) {
		return guardado.usuario, nil
	}
	usuario, err := c.fuente.UsuarioDe(correo)
	if err != nil {
		return usuario, err
	}
	c.mu.Lock()
	c.usuarios[clave] = rolesEnCache{usuario: usuario, vencen: c.ahora().Add(c.duracion)}
	c.mu.Unlock()
	return usuario, nil
}
