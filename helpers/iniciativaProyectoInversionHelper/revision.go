package iniciativaProyectoInversionHelper

import "github.com/astaxie/beego/logs"

// RevisarSubmodulo es el veredicto «Aprobado» de la OAP sobre un submódulo formulado, con la
// iniciativa En revisión OAP. El veredicto «Con observaciones» se da con AgregarObservacion, y el
// historial de observaciones no se borra. Después de cada veredicto la iniciativa puede cambiar de
// estado sola (ver cerrarRevision).
func (s *Servicio) RevisarSubmodulo(iniciativaID, clave string, solicitud SolicitudRevisarSubmodulo) (*SubmoduloVista, error) {
	q, err := s.solicitante(solicitud.Actor)
	if err != nil {
		return nil, err
	}
	ctx, err := s.cargarIniciativa(iniciativaID)
	if err != nil {
		return nil, err
	}
	carril := tareasPorEstado[ctx.estado.Codigo].aprobar
	if carril == nil {
		return nil, errorConflicto("Los submódulos se aprueban mientras la OAP revisa la iniciativa; esta está «%s».", ctx.estado.Nombre)
	}
	if _, err := s.autorizar(q, ctx, carril); err != nil {
		return nil, err
	}
	nodo, documento, err := ctx.submodulo(clave)
	if err != nil {
		return nil, err
	}
	if err := s.exigirRevisable(nodo, documento); err != nil {
		return nil, err
	}

	aprobado, err := s.sistema.EstadoSubmodulo(EstadoSubmoduloAprobado)
	if err != nil {
		return nil, err
	}
	guardada, err := s.repo.ActualizarSubmodulo(documento.ID, CambiosSubmodulo{
		Version:           solicitud.Version,
		EstadoSubmoduloID: aprobado.ID,
	})
	if err != nil {
		return nil, err
	}
	vista, err := s.vista(*guardada, s.validador.ValidarSubmodulo(nodo, ctx.datosIniciativa()))
	if err != nil {
		return nil, err
	}
	vista.EstadoIniciativa = s.cerrarRevision(iniciativaID)
	return vista, nil
}

// cerrarRevision aplica el cambio automático de una iniciativa En revisión OAP tras un veredicto
// (EstadoTrasRevision) y devuelve el estado al que pasó, o nil si no cambió. Relee la iniciativa
// para ver los veredictos de todos los revisores, y el cambio de estado es condicional: si otra
// solicitud ya la sacó de En revisión OAP (el otro de los dos últimos veredictos o un rechazo), no
// hace nada. Si falla, el veredicto ya quedó: solo se avisa en el log, y el cambio se aplica con el
// siguiente veredicto. Si queda Aprobado, genera su reporte (ver reporte.go).
func (s *Servicio) cerrarRevision(iniciativaID string) *Estado {
	ctx, err := s.cargarIniciativa(iniciativaID)
	if err != nil {
		logs.Warn("iniciativaProyectoInversion: no se pudo releer la iniciativa %s para cerrar la revisión: %v", iniciativaID, err)
		return nil
	}
	if ctx.estado.Codigo != EstadoIniciativaEnRevision {
		return nil
	}
	codigos, err := ctx.codigosEstadoSubmodulos(s.sistema)
	if err != nil {
		logs.Warn("iniciativaProyectoInversion: no se pudo cerrar la revisión de la iniciativa %s: %v", iniciativaID, err)
		return nil
	}
	destino := EstadoTrasRevision(codigos)
	if destino == "" {
		return nil
	}
	estado, err := s.cambiarEstado(ctx, destino, "")
	if err != nil {
		if !esConflicto(err) {
			logs.Warn("iniciativaProyectoInversion: no se pudo cerrar la revisión de la iniciativa %s: %v", iniciativaID, err)
		}
		return nil
	}
	if destino == EstadoIniciativaAprobada {
		s.generarReporteAlAprobar(ctx)
	}
	return &estado
}
