# Jugar por red: la PS5 juega un juego que se queda en el PC o en un NAS

*20/12/2026. Diseño, nada construido. **Elegido el 20/12/2026: B1** (la consola pide los trozos del `.p5z` a
MaxPack para el PC). Lo siguiente es la etapa 0, medir.*

## Qué queremos

Tienes los juegos en el PC (o en un NAS) y quieres jugarlos en la PS5 **sin copiarlos antes a la consola**.
Hoy MaxPack para la consola juega un `.p5z` o una imagen desde el SSD interno, el M.2 o un USB. La idea es que
la red sea un sitio más de donde jugar.

Kraken Mount 0.6.0 (19/12) ya guarda almacenes SMB, FTP y NFS: con ellos copia archivos, borra e **instala** un
`.pkg` leyéndolo por la red, sin copiarlo antes. Lo instalado acaba en la consola. Lo que proponemos aquí es otra
cosa: **jugar** un `.p5z` que sigue en el PC, sin instalarlo.

## Cómo lee hoy la consola un `.p5z` (lo que manda en el diseño)

1. **Al añadir el juego**, MaxPack para la consola abre el `.p5z` con el motor (`mp_play_open`) y saca a la
   caché del SSD interno solo los archivos sueltos: `sce_sys`, el ejecutable y los índices. Los volúmenes, que
   son casi todo el juego, se quedan dentro del `.p5z`.
2. **Al jugar**, MaxPack monta la carpeta del `.p5z` dentro del juego, en `/app0/p5z/` (un nullfs, solo lectura).
   Desde ahí **ampr-emu-ng** (nuestra versión, la del modo p5z) abre el archivo dentro del proceso del juego y
   lee los trozos comprimidos con `pread`. Después los descomprime.
3. **Una imagen** (`.exfat`, `.ffpkg`, `.ffpfs`, `.ffpfsc`) va por otro camino: el sistema la engancha como
   disco (LVD) y la monta con su sistema de archivos. Para eso necesita un archivo que el propio sistema de la
   consola pueda ver.

O sea: tanto ng como el montaje de imágenes necesitan **una ruta que el sistema de la consola vea**. Todo lo que
haga falta para la red pasa por dar esa ruta o por cambiar cómo lee ng.

### Lo que sabemos de la red en la PS5

- **No sabemos si el sistema de la 13.60 puede montar una carpeta SMB o NFS como disco.** Nadie lo hace:
  Kraken Mount y Dump Forge traen sus propios clientes SMB, FTP y NFS (Rust, GPL-3.0) dentro de su programa.
  Con ellos leen y escriben archivos, pero el sistema de la consola no ve esas carpetas como un disco.
- **Un juego sí puede usar la red.** Nuestra ng ya abre un socket dentro del juego (el servidor de diagnóstico de
  la versión de pruebas). Es la base del camino B.

### Velocidad

- Con GTA VI medimos el 06/12 que **la lectura normal de archivos de la consola, con el juego en marcha, da unos
  50 MB/s** y unos 55-65 ms por lectura. Daba igual el formato y el disco. El freno estaba en la consola, no en
  el USB.
- Un cable de red de 1 Gbit da unos **110 MB/s**. Por la red viajan los trozos **comprimidos**: un `.p5z` suele
  ocupar la mitad que el juego (Star Wars: 35 GB por 74 GB), así que 110 MB/s de red son unos 200 MB/s de juego.
  **La red por cable no debería ser el freno.**
- **El Wi-Fi sí puede serlo**: da menos y con más cortes. Lo recomendado será el cable, y lo diremos en pantalla.
- **Por la red no hemos medido nada.** Cada lectura tarda un poco más (ida y vuelta, y el disco del PC o del NAS).
  Un NAS con discos duros tarda más en cada lectura que un PC con SSD. Por eso el primer paso es medir.
- Para juegos muy pesados como GTA VI lo que va fluido sigue siendo el `.pkg` instalado. Jugar por red no cambia
  esa recomendación.

## Los caminos

### A. La consola monta la carpeta compartida como un disco

MaxPack monta una carpeta SMB o NFS del PC o del NAS en la consola, como si fuera un USB. Así todo funcionaría
como hoy: `.p5z` e imágenes, sin cambiar ng.

- **A favor:** sirve para todo y casi no toca lo que ya funciona.
- **En contra:** no sabemos si el sistema de la consola puede hacerlo. Antes habría que probarlo en tu consola, y
  para eso necesitamos tu permiso. Si el sistema no trae cliente SMB o NFS, este camino no existe.
  Además, si la red se corta, el sistema podría quedarse esperando, y eso puede colgar el juego o la consola.
- **Coste:** una prueba corta para saber si se puede. Si sale bien, poco más. Si sale mal, no hay nada que hacer.

### B. ng lee el `.p5z` por la red (mi elección)

ng aprende a pedir los trozos por la red en vez de leerlos de un archivo. No habla directamente con el PC: habla
con MaxPack para la consola, dentro de la propia consola (127.0.0.1). MaxPack para la consola es quien va a buscar
los trozos al PC o al NAS y **guarda en el SSD interno los que ya ha traído** (una caché con tope, por ejemplo
20 GB, que se vacía sola). La segunda vez que pasas por la misma zona ya no hace falta la red.

¿De dónde saca los trozos?

- **B1. Del PC con MaxPack para el PC abierto.** El PC ofrece sus juegos por HTTP (pedir un trozo de un archivo
  es lo más sencillo de HTTP). Se empareja con el **mismo código** que ya usas para enviar juegos a la consola,
  pero en sentido contrario. No hay que compartir carpetas en Windows ni poner contraseñas.
- **B2. De un NAS sin MaxPack.** MaxPack para la consola habla SMB o NFS directamente. Para eso hace falta un
  cliente SMB/NFS en el payload: podemos usar los de Dump Forge (GPL-3.0, como MaxPack) o escribir uno propio.
  Aquí sí habría que escribir la dirección del NAS, la carpeta y, si la pide, la contraseña.

B1 y B2 comparten casi todo: ng, la caché y las pantallas de la consola. Solo cambia de dónde vienen los bytes.

- **A favor:** no depende de nada que no sepamos del sistema. MaxPack controla los cortes: si la red se cae, puede
  esperar y reintentar, y avisarte en pantalla, en vez de que el juego se rompa sin más.
  La caché del SSD hace que la segunda vez vaya como desde disco.
- **En contra:** solo sirve para `.p5z`. Una imagen no se puede leer así (necesita el disco del paso 3).
  Para jugar una imagen por red, el PC la convierte antes a `.p5z` (ya sabe hacerlo, con un clic).
  Hay que cambiar ng y sacar una versión nueva (v0.5.1-maxpack.3). Si la red se corta mucho rato, el juego se
  queda quieto esperando: no hay magia.
- **Coste:** el más alto de los tres, repartido por etapas (abajo).

### C. Se copia mientras juegas

Es B, pero la caché no tiene tope: lo que se juega se queda en la consola, y en segundo plano se trae el resto.
Al final el juego está entero en el SSD y ya no hace falta la red.

- **A favor:** después de la primera vez, va como un juego copiado. Una imagen podría jugarse cuando termine de
  llegar entera (que ya es lo que hace hoy «Enviar a la consola»).
- **En contra:** ocupa el espacio del juego entero en la consola, que es justo lo que queríamos evitar. Es una
  opción más dentro de B, no un camino aparte. Se puede añadir después («Quedármelo en la consola»).

## Mi elección: B, empezando por B1

B no depende de nada que no sepamos de la consola, y B1 no te pide configurar nada: el PC ya conoce tus juegos y
ya estáis emparejados. Después, B2 añade los NAS aprovechando casi todo, y C es un interruptor más.
El camino A se puede probar aparte si quieres: si un día sale que la consola puede montar SMB, abriría las
imágenes por red, pero no hace falta para nada de lo anterior.

## Lo que verías (boceto en texto; antes de construir te enseñaré uno dibujado)

**En el PC, sección Consola:**

```
┌──────────────────────────────────────────────────────────┐
│  Jugar desde este PC                          [ ● Sí ]   │
│  Tu PS5 puede jugar estos juegos sin copiarlos.          │
│  Deja el PC encendido mientras juegas.                   │
│                                                          │
│   [portada] Star Wars: Galactic Racer      ✓ Compartido  │
│   [portada] Hades II                       ✓ Compartido  │
│   [portada] Mi juego (imagen)   [ Preparar para la red ] │
│                                                          │
│  Conexión: por cable · buena                             │
└──────────────────────────────────────────────────────────┘
```

**En la consola, Biblioteca:** los juegos del PC salen con los demás, con una etiqueta.

```
┌───────────────┐  ┌───────────────┐  ┌───────────────┐
│   [portada]   │  │   [portada]   │  │   [portada]   │
│  Star Wars    │  │  Hades II     │  │  Silksong     │
│  🖥 En el PC   │  │  🖥 En el PC   │  │  Consola      │
└───────────────┘  └───────────────┘  └───────────────┘
```

- Si el PC está apagado: la tarjeta sale en gris con «Enciende el PC para jugar».
- Si la red se corta jugando: aviso «Se ha perdido la conexión con el PC. Esperando…», y el juego sigue
  cuando vuelve.
- Por Wi-Fi: aviso suave «Por cable irá mejor».
- Lo técnico (tope de la caché, NAS, «Quedármelo en la consola») va plegado en «Opciones avanzadas».

## Cosas que hay que resolver por el camino

- **El PC no puede dormirse** mientras la consola juega: MaxPack para el PC lo mantiene despierto, como ya hace en
  un trabajo largo.
- **El cortafuegos de Windows** preguntará la primera vez que el PC ofrezca sus juegos. Lo explicaremos en la
  pantalla.
- **Solo se juega en casa:** el PC solo atiende a la consola emparejada y a la red local, y solo enseña los juegos
  que tú marques.
- **Los archivos sueltos** del paso 1 se traen una vez por la red al añadir el juego (son pocos). Hace falta que el
  motor lea el `.p5z` por la red o que el PC los mande ya sacados.

## Coste, por etapas (cada una se puede parar)

| Etapa | Qué | Dónde |
|---|---|---|
| 0. Medir | Un payload de prueba que lee un `.p5z` del PC por la red y mide MB/s y tiempo por lectura, con y sin juego en marcha. Necesita tu permiso para probar en la consola. Si sale mal, paramos aquí. | consola, PC (un servidor mínimo) |
| 1. ng por red | ng pide los trozos a MaxPack para la consola por 127.0.0.1; una línea nueva en `maxpack.image` dice que el `.p5z` está en la red. Versión ng v0.5.1-maxpack.3. | ng, consola |
| 2. La caché y el PC | MaxPack para la consola trae los trozos, los guarda en el SSD y aguanta cortes. MaxPack para el PC ofrece los juegos marcados, empareja y no deja dormir al PC. | consola, PC, motor |
| 3. Pantallas | El interruptor y la lista en el PC; la etiqueta, los avisos y la tarjeta gris en la consola. Boceto dibujado antes. | PC, consola |
| 4. NAS (B2) | Cliente SMB/NFS en la consola; pantalla para añadir un NAS. | consola |
| 5. Opcional | «Quedármelo en la consola» (C); probar el camino A para imágenes. | consola |

Las etapas 1 a 3 son el grueso: varias sesiones de trabajo y al menos dos pruebas en tu consola (la de la
etapa 0 y la de jugar de verdad tras la 2).
