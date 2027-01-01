# AstroSession-Creator

Programa en Go que crea las carpetas de una sesion de astrofotografia y pasa ahi los archivos de
captura. Tiene ventana (macOS y Windows, con Wails) y version de terminal (tambien Linux). Lee capturas de ASIAIR y N.I.N.A.; falta probarlo con una sesion real de N.I.N.A.

## Mapa
- `main.go`: orden de las preguntas (fotos, objeto, fecha) y rutas de la sesion
- `library.go`: con una carpeta `AstroPhotography`, elige `<programa>/<camara>/Objects` segun las fotos; fuera de lugar, pregunta
- `overview.go`: resumen de lo que ya hay, y noches y objetos que se proponen segun las fotos
- `memory.go`: carpetas recordadas en cada computadora y busqueda de discos del ASIAIR
- `settings.go`: equipo, exposicion, ganancia y temperatura segun el encabezado de cada foto
- `nina.go`: lee de los perfiles de N.I.N.A. donde guarda las fotos; solo lee
- `history.go`: `AstroSession history.csv`, un renglon por archivo movido
- `exposure.go`: horas por filtro y filtros sin flats; `open.go`: abre la carpeta si se pide
- `collection.go`: opcion `all`, toda la coleccion con horas y noches sin flats; solo lee
- `preview.go`, `fitsimage.go`, `photos.go`: imagenes de la coleccion (JPG y PNG de `Final`, FITS a color) y fotos de cada
  noche; solo leen. `walkPhotos` (`scan.go`) lee varios encabezados a la vez sin cambiar el orden
- `angle.go`: angulo de la camara (uno y su opuesto son iguales); `awake_*.go`: la computadora no se duerme mientras
  `carryOut` trabaja; `eject*.go`: expulsa los discos despues de cerrar, porque la app corre desde el disco
- `nights.go`: como estuvo cada noche y que fotos revisar, comparadas solo con las de su noche; `judge.go` mide cada foto y
  `nightlog.go` lee los logs del ASIAIR, N.I.N.A. y PHD2. Solo avisa.
  `logcheck.go`: que fallo en las ultimas noches segun sus logs, para Checkup; sus limites estan en `logRules`. `filters.go`: nombres comunes de filtros, solo al mostrar
- `parcels.go`: lo que se guarda fuera de las noches: videos, bias, darks y Seestar. De `MyWorks` (la memoria del Seestar) solo se copia
- `seestar.go`: fotos del Seestar en la coleccion; `notes.go`: metas y notas
  (`AstroSession notes.json`, junto a las fotos) y noches para AstroBin
- `calibration.go`: recuerda cuando repetir bias y darks; los lee de las carpetas `Bias*` y `Dark*` junto a `Objects`
- `checkup.go`: pestana Checkup y fechas de cuidado del equipo (`AstroSession checks.json`, junto a las fotos); `ninacheck.go`:
  compara perfiles y plugins de N.I.N.A., solo lee. `catalog/plugins.tsv`: textos a mano, fechas con `plugins.py` antes de publicar
- `videos.go`: videos de planetas a `Videos/`, junto a `Objects`; camara y fecha salen de los metadatos (encabezado SER y el `.txt`)
- `backup.go`: segunda copia en otro disco (nunca borra ni reemplaza), copia de perfiles, secuencias y Target Scheduler en `NINA settings`,
  y avisos de espacio y de flats de la ultima noche
- `verify.go`: lee las dos copias completas y las compara; no repara nada
- `outlook.go`: vista previa apilada de cada objeto, guardada en la computadora; `stack.go` lee y suma los lights, `align.go`
  los alinea por estrellas y `develop.go` aclara el resultado. Solo leen. `shelf` y `files` (`window.go`): la coleccion no
  espera a la lectura de fotos, pero si a una transferencia
- `sessions.go`: escribe `PixInsight/All sessions.txt` si el objeto esta en varios equipos
- `window.go`: lo que hace la ventana, sin Wails (`desk`); usa el mismo motor que la terminal. `dialog.go`: convierte
  las preguntas del motor en preguntas de la ventana (interfaz `front` de `ui.go`) y recuerda las respuestas
- `window_app.go` (tag `window`): conecta `desk` con la pagina de `window/page/`; `window_off.go`: version de terminal;
  `window_drive.go` (tag `windowtest`): recorrido automatico, nunca se publica
- `window/bundle.sh`: arma la app de macOS; `window/windows/`: origen de `rsrc_windows_amd64.syso` (icono y manifiesto)
- `disk_*.go`: espacio libre y si dos rutas estan en el mismo disco
- `import.go`: elige lo de la sesion, muestra la vista previa y, al confirmar, crea carpetas y pasa los archivos
- `scan.go`, `fits.go`: recorren la carpeta y leen los encabezados FITS
- `night.go`: fechas y noches; `target.go`: separa los objetos escritos
- `ui.go`: estilo de la pantalla (colores, preguntas, avisos, progreso); usar sus funciones. La vista previa se arma en `import.go`
- `basedir.go`: donde se crean las carpetas (junto al binario o directorio actual)
- `config.go`: nombres de carpetas, meses y formato del nombre del objeto
- `resolve.go`: identifica el objeto y evita carpetas repetidas; `catalog.go`: catalogo incluido y sugerencias
- `catalog/`: datos de OpenNGC y Stellarium (por eso el repo es GPL-3.0); `objects.tsv` lo genera `build.py`, no editar a mano
- `api.go`: consulta a SIMBAD, solo si no esta en el catalogo
- `fileops.go`: mover en el mismo disco, copiar y verificar entre discos
- `AstroSession.command` (macOS: ventana; Linux: terminal) y `AstroSession.bat` (Windows: ventana): bajan la ultima version y la abren,
  y se reemplazan a si mismos. `launcher_test.go` los corre en cada sistema: un lanzador roto se propagaria solo
- `.github/workflows/deploy.yml`: compila y publica binarios al subir un tag `v*`; `windows-window.yml`:
  usa la ventana en un Windows real con fotos de mentira (`window/check/`) antes de publicar; a mano prueba tambien el `.bat`

## Comandos
- Correr: `go run .` busca la biblioteca desde el directorio actual. Para probar, compilar con
  `go build -o <carpeta-temporal>/astro .` y ejecutarlo por ruta absoluta: la busca junto al binario
- Ventana: `go run -tags window .`; app de macOS: `window/bundle.sh <carpeta>`
- Revisar: `go vet ./...` y `go vet -tags window .`
- Probar: `go test ./...`

## Propio de este proyecto
- Zona roja: todo lo que mueve, renombra o borra archivos (`fileops.go` y `runCopy` en
  `import.go`). Las capturas no se pueden repetir: nunca sobreescribir, ni borrar un original sin
  comprobar antes que su copia es identica.
- Mismo disco: se mueve (rename). Otro disco: se copia, se verifica y al final se borra el original.
  Solo `removeOriginal` borra. Si quedan otros objetos de esa noche, flats y logs no se quitan.
- `Night_12` es la noche del 11 al 12: la carpeta lleva el dia en que amanece. N.I.N.A.
  (`$$DATEMINUS12$$`) usa el dia en que empieza.
- Al probar el binario, usar un `HOME` temporal: guarda las carpetas recordadas en la configuracion del usuario.
- Probar siempre con archivos de mentira, nunca con capturas reales.
- Debe funcionar en Windows, macOS y Linux: rutas con `filepath`.
- Dependencia aprobada: Wails, solo detras del tag `window`. Lo demas, biblioteca estandar, salvo que se apruebe otra.
- Solo `carryOut` (`import.go`) ejecuta una sesion, para la ventana y la terminal; lo demas (videos, bias, darks, Seestar), `carryExtra`. Los lights pasan al final: mientras
  queden en el origen, el objeto se vuelve a ofrecer y una transferencia cortada se puede completar.

## Revisor por defecto
- Actuar como staff engineer: probar la hipotesis del usuario antes de adoptarla.
- Buscar casos limite, fallas, condiciones de carrera y fugas de datos.
- Criticas concretas con `archivo:linea`, ordenadas por severidad. Decir cuando se adivina.

## Forma de escribir
- El chat en espanol de Mexico. Lo que queda en el repo (docs, comentarios, commits, PRs) en ingles.
  Excepcion: un documento para alguien no tecnico va en su idioma.
- Markdown de software: enlaces con ancla, nada de "seccion N".
- Cambio visible (comandos, variables, rutas, APIs, arquitectura): actualizar sus docs en la misma
  tarea. Si se retracta un dato, buscar todas sus repeticiones.
- Commits: asunto corto y cuerpo de maximo 3 lineas.

## Arquitectura
- Specs y planes en `docs/superpowers/`. Lo construido se describe en `docs/architecture-as-built.md`.
- Completar cada tema al alcance del diseno; no hacer una version basica para rehacerla.

## Riesgo antes de editar
- Leer el codigo real antes de cambiarlo.
- Flujo: brainstorming, plan, TDD, simplificar, verificar, revision, entrega. Lo trivial se salta pasos.
- Zona roja (no lo atrapa una prueba ni el compilador: mover, renombrar
  o borrar archivos): modelo mas capaz y revision adversarial. Si hay duda, es roja.

## Pruebas
- Primero la lista de escenarios, despues una prueba a la vez.
- Afirmar contra algo real (esquema, codigo de error), no contra constantes inventadas.
- Cada prueba negativa lleva un control positivo.
- Ver cada prueba importante fallar al menos una vez (romper lo que protege y restaurar).
- Al tocar el flujo de mover archivos, verificar tambien de extremo a extremo en una carpeta temporal.
- Pruebas dirigidas mientras se trabaja; la suite completa al hacer commit.

## Entrega
- Terminar un lote coherente antes de compilar y probar.
- PRs siempre en borrador; marcarlos listos solo con permiso.
- La revision de codigo es manual, con Codex. El agente no la lanza: termina, se detiene y da el
  comando (`/codex:review`, o `/codex:adversarial-review` en zona roja). Es lo ultimo que escribe.
- Esto anula los pasos de revision de cualquier skill. No lanzar subagentes revisores.
- Trabajo ya commiteado: revisar con `--base main`.
- Si Codex falla, mostrar el error y preguntar; no sustituirlo en silencio.
- Una ronda; segunda solo si el arreglo abre decisiones nuevas. Spec en prosa: solo si trae razonamiento nuevo.
- Trabajar en linea por defecto; subagentes solo para tareas independientes.
- Al estimar, separar escribir codigo de verificarlo; lo lento suele ser lo que depende de terceros.

## Planes por fases
- Antes de cualquier tarea, si conviene otro modelo o esfuerzo, decirlo y detenerse.
- `frontier` solo con motivo y confirmacion. El plan resuelve cada nivel a nombres de Claude y de
  Codex, con fecha; se vuelven a resolver al ejecutar.
- Tabla de sesiones: fases seguidas del mismo nivel van juntas (hasta ~300k de contexto).
- El plan se ejecuta con "ejecuta la sesion N". Cada requisito tiene ID y una fase cierra cuando
  cada ID tiene prueba o archivo que lo demuestre. Un plan no autoriza commits.
- Cada fase lleva nivel de modelo (`top` o `mid`) y esfuerzo (`low`, `medium`, `high`). Antes de
  tocar codigo, decir fase, nivel, esfuerzo y modelo actual; si no coincide, parar y pedir cambio.
- El spec se escribe en la misma sesion que el plan.
- El plan no lleva codigo: archivos, interfaces, escenarios de prueba y criterio de terminado.

## Pendientes y bugs
- Bug diferido: `docs/known-bugs.md`. Entregado sin verificar: `docs/pending-verification.md`,
  antes del merge.
- Hallazgos de revision: `docs/code-review/AAAA-MM-DD-<tema>.md`. Lo no construido: `ROADMAP.md`.
- Cambios sin commit de otra sesion: nunca descartarlos ni hacer stash. Al commitear con permiso,
  incluirlos en la misma rama (commit aparte si no tienen relacion); preguntar si hay secretos,
  zona roja o no compila.

## Ramas y merge
- "Una rama nueva y asi" es una sola rama; antes de crear otra, preguntar.
- "Commit de todo en X/": `git add X/` y un mensaje por carpeta.
- Merge solo si se pide, con squash. Una duda posterior a la aprobacion la anula.

## Contexto
- Sesiones cortas y de un solo tema. Acotar la salida de los comandos y siempre `git log -n`.
- Web: un intento enfocado; si es un documento grande que falla, pedir que lo descarguen.
- Con una falla, leer primero la evidencia (logs, trazas) y despues el codigo.

## Documentos
| Archivo | Cuando leerlo |
| --- | --- |
| `docs/gotchas-<area>.md` | antes de editar esa area |
| `docs/known-bugs.md` | al diferir o retomar un bug |
| `docs/pending-verification.md` | algo entregado sin verificar, antes del merge |

## Comunicacion
- Hablar en espanol, frases cortas. Dar una recomendacion, no un catalogo.
- Decir que se probo y que no.
- No preguntar lo que ya esta en el proyecto.
- Sin narrar el razonamiento ni repetir lo que ya se ve en el diff o en los docs.
- No dar la razon por reflejo: verificar primero y decir que parte esta mal y por que.

## No asumir
Antes de recomendar comprar, contratar, provisionar o fabricar algo, confirmarlo en la fuente real.
Lo que no se pueda verificar se marca **"sin confirmar"**, y no se saca conclusion de ello.
Antes de citar un dato del proyecto (ruta, nombre, variable), buscarlo en el codigo.

## Alcance
Solo lo que se pidio. Si implica un cambio grande no pedido, decirlo y preguntar antes.
Un bug o pendiente diferido no se arregla sin permiso.

## Si un comando falla, parar
Reportar la salida y pedir al usuario que lo corra; no reintentar ni rodearlo. Excepcion: un
error de dedo evidente. En ciclos de generar y verificar, maximo 2 o 3 intentos; la misma falla
dos veces es estructural: diagnosticar y reportar.
Si falla una instalacion, parar y pedir ayuda; no cambiar de metodo por cuenta propia.

## Git
No hacer commits ni push sin que se pidan, ni proponerlos al terminar. Sin atribucion de IA.
Un permiso autoriza como trabajar, no inventar trabajo, y vale para una sola rama.

## Disco
Borrar al terminar los temporales que uno creo. No borrar archivos del usuario.

## CLAUDE.md corto
Aqui solo lo que se necesita en cada sesion. El detalle va en `docs/` y se enlaza.
Cada hecho vive en un solo lugar. Un gotcha nuevo va en `docs/gotchas-<area>.md`; aqui solo una
linea si debe aplicar siempre.
