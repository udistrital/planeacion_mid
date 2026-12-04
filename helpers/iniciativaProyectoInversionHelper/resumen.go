package iniciativaProyectoInversionHelper

// Resumen arma la vista general: estado de la iniciativa y de cada submódulo, por módulo, y lo que
// el usuario puede hacer con ella y con cada submódulo. Quien no es de la OAP solo consulta las
// iniciativas de sus unidades (403 si no).
func (s *Servicio) Resumen(iniciativaID string, actor Actor) (*ResumenIniciativa, error) {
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
	codigos, err := ctx.codigosEstadoSubmodulos(s.sistema)
	if err != nil {
		return nil, err
	}
	permisos, fueraDeFechas, err := s.permisosDe(q, ctx.plan, ctx.estado.Codigo, codigos, &fechasDeConsulta{servicio: s})
	if err != nil {
		return nil, err
	}
	dependientes := dependientesPorSubmodulo(ctx.definicion)
	modulos := make([]ResumenModulo, 0, len(ctx.definicion.Modulos))
	for _, modulo := range ctx.definicion.Modulos {
		resumenModulo := ResumenModulo{Clave: modulo.Clave(), Nombre: modulo.Nombre, Submodulos: []ResumenSubmodulo{}}
		for _, nodo := range modulo.Hijos {
			documento, err := ctx.documento(nodo)
			if err != nil {
				return nil, err
			}
			estado, err := s.sistema.EstadoSubmoduloPorID(documento.EstadoSubmoduloID)
			if err != nil {
				return nil, err
			}
			resumenModulo.Submodulos = append(resumenModulo.Submodulos, ResumenSubmodulo{
				Clave:         nodo.Clave(),
				Nombre:        nodo.Nombre,
				Estado:        estado,
				Accion:        accionDeSubmodulo(permisos, estado.Codigo),
				Observaciones: len(documento.Observaciones),
				Dependientes:  dependientes[nodo.Clave()],
			})
		}
		modulos = append(modulos, resumenModulo)
	}
	resumen := &ResumenIniciativa{
		ID:            ctx.plan.ID,
		Nombre:        ctx.plan.Nombre,
		DependenciaID: ctx.plan.DependenciaID,
		Estado:        ctx.estado,
		FueraDeFechas: fueraDeFechas,
		Permisos:      permisos,
		Modulos:       modulos,
	}
	if ctx.estado.Codigo == EstadoIniciativaRechazada {
		resumen.MotivoRechazo = ctx.plan.MotivoRechazo
	}
	return resumen, nil
}

// dependientesPorSubmodulo da, por clave de submódulo, las claves de los submódulos que leen datos
// de él, en el orden de la plantilla (nunca nil).
func dependientesPorSubmodulo(definicion *Definicion) map[string][]string {
	submodulos := definicion.Submodulos()
	dependientes := make(map[string][]string, len(submodulos))
	for _, submodulo := range submodulos {
		dependientes[submodulo.Clave()] = []string{}
	}
	for _, submodulo := range submodulos {
		for origen := range dependenciasDe(submodulo) {
			if lista, existe := dependientes[origen]; existe {
				dependientes[origen] = append(lista, submodulo.Clave())
			}
		}
	}
	return dependientes
}

// Definicion devuelve la construcción de la plantilla de la iniciativa.
func (s *Servicio) Definicion(iniciativaID string) (*Definicion, error) {
	ctx, err := s.cargarIniciativa(iniciativaID)
	if err != nil {
		return nil, err
	}
	return ctx.definicion, nil
}
