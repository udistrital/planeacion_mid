package iniciativaProyectoInversionHelper

import (
	"net/http"
	"strings"
)

// contextoIniciativa es lo que un caso de uso necesita de una iniciativa: su plan, la definición de
// su plantilla, su estado y los datos guardados de cada submódulo, por clave.
type contextoIniciativa struct {
	plan       *Plan
	definicion *Definicion
	estado     Estado
	submodulos map[string]SubmoduloIniciativa
}

// cargarIniciativa carga la iniciativa: un plan activo de tipo IPI_SP que no es
// plantilla y apunta a la suya (formato_id). El plan y los submódulos se piden a la
// vez porque los dos solo necesitan el id; si el plan falla, manda su error.
func (s *Servicio) cargarIniciativa(iniciativaID string) (*contextoIniciativa, error) {
	var lista []SubmoduloIniciativa
	var errLista error
	listados := make(chan struct{})
	go func() {
		defer close(listados)
		lista, errLista = s.repo.ListarSubmodulos(iniciativaID)
	}()
	plan, err := s.repo.ObtenerPlan(iniciativaID)
	<-listados
	if err != nil {
		if ComoErrorNegocio(err).Status == http.StatusNotFound {
			return nil, iniciativaNoExiste()
		}
		return nil, err
	}
	tipo, err := s.sistema.TipoPlanIniciativa()
	if err != nil {
		return nil, err
	}
	if plan.TipoPlanID != tipo.ID || plan.Formato || !plan.Activo || strings.TrimSpace(plan.FormatoID) == "" {
		return nil, iniciativaNoExiste()
	}
	definicion, err := s.definiciones.Definicion(plan.FormatoID)
	if err != nil {
		return nil, err
	}
	estado, err := s.sistema.EstadoIniciativaPorID(plan.EstadoPlanID)
	if err != nil {
		return nil, err
	}
	if errLista != nil {
		return nil, errLista
	}
	submodulos := make(map[string]SubmoduloIniciativa, len(lista))
	for _, submodulo := range lista {
		submodulos[submodulo.Submodulo] = submodulo
	}
	return &contextoIniciativa{plan: plan, definicion: definicion, estado: estado, submodulos: submodulos}, nil
}

func iniciativaNoExiste() *ErrorNegocio {
	return errorNoEncontrado("La iniciativa no existe o fue eliminada.")
}

// documento devuelve los datos guardados del submódulo. Si faltan, la iniciativa
// quedó incompleta (p. ej. la plantilla ganó un submódulo después de crearla).
func (c *contextoIniciativa) documento(nodo *Nodo) (*SubmoduloIniciativa, error) {
	documento, existe := c.submodulos[nodo.Clave()]
	if !existe {
		return nil, nuevoError(http.StatusInternalServerError,
			"La iniciativa está incompleta: le falta el submódulo «%s». Comuníquese con el administrador del sistema.", nodo.Nombre).
			conDetalle("la iniciativa %s no tiene documento en submodulo_iniciativa para %s", c.plan.ID, nodo.Clave())
	}
	return &documento, nil
}

// submodulo devuelve el nodo de la plantilla y los datos guardados del submódulo; 404 si la
// plantilla no lo tiene.
func (c *contextoIniciativa) submodulo(clave string) (*Nodo, *SubmoduloIniciativa, error) {
	nodo := c.definicion.Submodulo(clave)
	if nodo == nil {
		return nil, nil, errorNoEncontrado("El submódulo solicitado no existe en esta iniciativa.")
	}
	documento, err := c.documento(nodo)
	return nodo, documento, err
}

// datosIniciativa devuelve una copia del mapa submódulo -> datos.
func (c *contextoIniciativa) datosIniciativa() map[string]Datos {
	datos := make(map[string]Datos, len(c.submodulos))
	for clave, submodulo := range c.submodulos {
		datos[clave] = submodulo.Datos
	}
	return datos
}

// codigosEstadoSubmodulos devuelve el código del estado de cada submódulo, en el orden de la plantilla.
func (c *contextoIniciativa) codigosEstadoSubmodulos(sistema *catalogosSistema) ([]string, error) {
	submodulos := c.definicion.Submodulos()
	codigos := make([]string, 0, len(submodulos))
	for _, nodo := range submodulos {
		documento, err := c.documento(nodo)
		if err != nil {
			return nil, err
		}
		estado, err := sistema.EstadoSubmoduloPorID(documento.EstadoSubmoduloID)
		if err != nil {
			return nil, err
		}
		codigos = append(codigos, estado.Codigo)
	}
	return codigos, nil
}
