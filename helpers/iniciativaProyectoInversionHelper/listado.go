package iniciativaProyectoInversionHelper

import (
	"sort"
	"strconv"
	"strings"

	"github.com/astaxie/beego/logs"
)

// ListarIniciativas lista las iniciativas activas que el usuario consulta (la OAP, todas; los
// demás, las de sus unidades), de la más reciente a la más antigua, con su número, su estado
// general, lo que el usuario hace con cada una y si está fuera de las fechas de su unidad.
func (s *Servicio) ListarIniciativas(actor Actor) ([]IniciativaListado, error) {
	q, err := s.solicitante(actor)
	if err != nil {
		return nil, err
	}
	tipo, err := s.sistema.TipoPlanIniciativa()
	if err != nil {
		return nil, err
	}
	// Sin filtrar por activo: el número se cuenta sobre todas las iniciativas.
	planes, err := s.repo.BuscarPlanes(map[string]string{"tipo_plan_id": tipo.ID, "formato": "false"})
	if err != nil {
		return nil, err
	}
	numeros := numerarPorCreacion(planes)

	nombresDeDependencias := nombresDependencias{fuente: s.dependencias, nombres: map[string]string{}}
	fechas := fechasDeConsulta{servicio: s}
	iniciativas := make([]IniciativaListado, 0, len(planes))
	for i := range planes {
		plan := &planes[i]
		if !plan.Activo {
			continue
		}
		visible, err := q.puedeConsultar(plan.DependenciaID)
		if err != nil {
			return nil, err
		}
		if !visible {
			continue
		}
		estado, err := s.sistema.EstadoIniciativaPorID(plan.EstadoPlanID)
		if err != nil {
			return nil, err
		}
		permisos, fueraDeFechas, err := s.permisosDe(q, plan, estado.Codigo, nil, &fechas)
		if err != nil {
			return nil, err
		}
		iniciativas = append(iniciativas, IniciativaListado{
			ID:                plan.ID,
			Numero:            numeros[plan.ID],
			Nombre:            plan.Nombre,
			DependenciaID:     plan.DependenciaID,
			DependenciaNombre: nombresDeDependencias.de(plan.ID, plan.DependenciaID),
			Responsable:       plan.ResponsableNombre,
			Estado:            estado,
			Accion:            accionEnListado(permisos),
			FueraDeFechas:     fueraDeFechas,
			VerReporte:        permisos.VerReporte,
			FechaCreacion:     plan.FechaCreacion,
		})
	}
	sort.SliceStable(iniciativas, func(i, j int) bool { return iniciativas[i].Numero > iniciativas[j].Numero })
	return iniciativas, nil
}

// FuenteNombreDependencia devuelve el nombre de una dependencia (la implementa ClienteUnidades).
type FuenteNombreDependencia interface {
	NombreDependencia(dependenciaID int) (string, error)
}

// nombresDependencias guarda, durante un listado, el nombre de cada dependencia según
// Oikos, para consultar cada una una sola vez.
type nombresDependencias struct {
	fuente  FuenteNombreDependencia
	nombres map[string]string
}

// de devuelve el nombre de la dependencia de la iniciativa planID. Queda vacío si no hay
// fuente, si el id no es un número o si Oikos falla; en esos casos el motivo va al log
// y el listado sale igual.
func (n nombresDependencias) de(planID, dependenciaID string) string {
	dependenciaID = strings.TrimSpace(dependenciaID)
	if n.fuente == nil || dependenciaID == "" {
		return ""
	}
	if nombre, consultada := n.nombres[dependenciaID]; consultada {
		return nombre
	}
	nombre := ""
	id, err := strconv.Atoi(dependenciaID) // NombreDependencia recibe un int
	if err == nil {
		nombre, err = n.fuente.NombreDependencia(id)
	}
	if err != nil {
		logs.Warn("iniciativaProyectoInversion: sin nombre para la dependencia %q de la iniciativa %s: %v", dependenciaID, planID, err)
		nombre = ""
	}
	n.nombres[dependenciaID] = nombre
	return nombre
}

// numerarPorCreacion da a cada plan su consecutivo por fecha de creación (y por
// _id si dos tienen la misma fecha), empezando en 1.
func numerarPorCreacion(planes []Plan) map[string]int {
	ordenados := append([]Plan(nil), planes...)
	sort.SliceStable(ordenados, func(i, j int) bool {
		if ordenados[i].FechaCreacion != ordenados[j].FechaCreacion {
			return ordenados[i].FechaCreacion < ordenados[j].FechaCreacion
		}
		return ordenados[i].ID < ordenados[j].ID
	})
	numeros := make(map[string]int, len(ordenados))
	for i, plan := range ordenados {
		numeros[plan.ID] = i + 1
	}
	return numeros
}
