<!--
  ishadrive-files: buscador.

  El del proyecto original obliga a escribir y pulsar Enter, y recorre el disco
  entero en cada consulta. Aqui se busca mientras se escribe contra el indice
  en memoria (ver http/indice.go), con filtros de tipo y de fecha y con las
  ultimas busquedas a mano, como en Drive.

  Los filtros viven en FiltrosBusqueda.vue porque se usan tambien en la pagina
  de resultados y tienen que ser identicos en los dos sitios.
-->
<template>
  <!-- Capa invisible para cerrar al hacer clic fuera. Va por debajo del
       panel y por encima de todo lo demas: no se ve, pero recoge el clic. -->
  <div v-if="active" class="buscador-fuera" @click="cerrar"></div>

  <div id="search" @click="abrir" v-bind:class="{ active }">
    <div id="input">
      <!-- La lupa se queda siempre a la izquierda, como en Drive: la flecha de
           volver del proyecto original cambiaba el icono al abrir y la barra
           daba un salto. -->
      <i class="material-icons buscador-lupa">search</i>
      <input
        type="text"
        ref="entrada"
        v-model="texto"
        :autofocus="active"
        aria-label="Buscar en ishadrive"
        placeholder="Buscar en ishadrive"
        @keyup.enter="verTodos"
        @keyup.esc="cerrar"
      />
      <button
        v-if="active"
        class="action buscador-cerrar"
        @click.stop="texto ? limpiar() : cerrar()"
        :aria-label="texto ? 'Borrar' : 'Cerrar'"
        :title="texto ? 'Borrar' : 'Cerrar'"
      >
        <i class="material-icons">close</i>
      </button>
    </div>

    <div id="result" ref="panel">
      <div @click="filtros?.cerrar()">
        <filtros-busqueda
          ref="filtros"
          v-model:tipo="tipo"
          v-model:cuando="cuando"
        />

        <!-- Sin nada escrito: las ultimas busquedas -->
        <ul v-if="!hayConsulta && recientes.length" class="buscador-lista">
          <li v-for="(r, i) in recientes" :key="i">
            <a @click="repetir(r)">
              <i class="material-icons buscador-reloj">history</i>
              <span class="buscador-nombre">{{ r }}</span>
              <i class="material-icons buscador-olvidar" @click.stop="olvidar(i)"
                >close</i
              >
            </a>
          </li>
        </ul>

        <p v-else-if="!hayConsulta" class="buscador-aviso">
          Escribe para buscar en todos tus archivos.
        </p>

        <p v-else-if="buscando" class="buscador-aviso">Buscando…</p>

        <p v-else-if="!resultados.length" class="buscador-aviso">
          No hay nada que coincida.
        </p>

        <ul v-else class="buscador-lista">
          <li v-for="(r, i) in resultados.slice(0, 8)" :key="i">
            <a @click="irA(r)">
              <i v-if="r.isDir" class="material-icons buscador-carpeta">folder</i>
              <span
                v-else
                class="buscador-insignia"
                :style="{ background: insignia(r).color }"
                >{{ insignia(r).texto }}</span
              >
              <span class="buscador-nombre">{{ r.name }}</span>
              <span class="buscador-donde">{{ carpetaDe(r.path) }}</span>
            </a>
          </li>
        </ul>

        <div v-if="hayConsulta && !buscando" class="buscador-pie">
          <span>
            {{ resultados.length }}
            {{ resultados.length === 1 ? "resultado" : "resultados" }}
            <template v-if="milisegundos !== null">
              · <span class="buscador-tiempo">{{ milisegundos }} ms</span>
            </template>
          </span>
          <a v-if="resultados.length > 8" @click="verTodos">
            Ver todos <i class="material-icons">arrow_forward</i>
          </a>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, ref, watch } from "vue";
import { useRouter } from "vue-router";
import { storeToRefs } from "pinia";
import { fetchJSON } from "@/api/utils";
import { useLayoutStore } from "@/stores/layout";
import FiltrosBusqueda from "@/components/FiltrosBusqueda.vue";

const CLAVE_RECIENTES = "ishadrive-busquedas";
const CUANTAS_RECIENTES = 6;

const layoutStore = useLayoutStore();
const router = useRouter();
const { currentPromptName } = storeToRefs(layoutStore);

const texto = ref("");
const tipo = ref("");
const cuando = ref("");
const active = ref(false);
const buscando = ref(false);
const resultados = ref<any[]>([]);
const milisegundos = ref<number | null>(null);
const entrada = ref<HTMLInputElement | null>(null);
const filtros = ref<InstanceType<typeof FiltrosBusqueda> | null>(null);

const recientes = ref<string[]>(leerRecientes());

// Con filtros puestos ya hay algo que buscar aunque no se escriba nada:
// "todos los PDF de esta semana" es una busqueda legitima.
const hayConsulta = computed(
  () => texto.value.trim() !== "" || tipo.value !== "" || cuando.value !== ""
);

watch(currentPromptName, (nuevo, viejo) => {
  active.value = nuevo === "search";
  if (active.value) {
    nextTick(() => entrada.value?.focus());
  } else if (viejo === "search") {
    resultados.value = [];
    filtros.value?.cerrar();
  }
});

// Buscar mientras se escribe. La espera evita lanzar una consulta por tecla:
// escribiendo "presupuesto" serian once viajes al servidor de los que solo
// importa el ultimo.
let temporizador: ReturnType<typeof setTimeout> | null = null;
watch([texto, tipo, cuando], () => {
  if (temporizador) clearTimeout(temporizador);
  if (!hayConsulta.value) {
    resultados.value = [];
    buscando.value = false;
    milisegundos.value = null;
    return;
  }
  buscando.value = true;
  temporizador = setTimeout(buscar, 200);
});

async function buscar() {
  const arranque = performance.now();
  try {
    const p = new URLSearchParams();
    p.set("q", texto.value.trim());
    if (tipo.value) p.set("tipo", tipo.value);
    if (cuando.value) p.set("cuando", cuando.value);

    const res = await fetchJSON<any>(`/api/buscar?${p.toString()}`, {});
    resultados.value = res?.items ?? [];
  } catch {
    resultados.value = [];
  } finally {
    // El tiempo que de verdad tardo, no un numero de adorno: si algun dia el
    // buscador se pone lento, aqui se va a ver antes de que nadie se queje.
    milisegundos.value = Math.round(performance.now() - arranque);
    buscando.value = false;
  }
}

function abrir() {
  if (!active.value) layoutStore.showHover("search");
}

function cerrar(e?: Event) {
  e?.stopPropagation();
  e?.preventDefault();
  layoutStore.closeHovers();
}

function limpiar() {
  texto.value = "";
  resultados.value = [];
  milisegundos.value = null;
  entrada.value?.focus();
}

function irA(r: any) {
  recordar();
  cerrar();
  router.push({ path: "/files" + encodeURI(r.path) + (r.isDir ? "/" : "") });
}

function verTodos() {
  if (!hayConsulta.value) return;
  recordar();
  cerrar();
  router.push({
    path: "/buscar",
    query: {
      q: texto.value.trim() || undefined,
      tipo: tipo.value || undefined,
      cuando: cuando.value || undefined,
    },
  });
}

function repetir(consulta: string) {
  texto.value = consulta;
  entrada.value?.focus();
}

// --- las ultimas busquedas ---------------------------------------------------

function leerRecientes(): string[] {
  try {
    const crudo = localStorage.getItem(CLAVE_RECIENTES);
    return crudo ? JSON.parse(crudo) : [];
  } catch {
    return [];
  }
}

function guardarRecientes() {
  try {
    localStorage.setItem(CLAVE_RECIENTES, JSON.stringify(recientes.value));
  } catch {
    // Sin espacio o sin permiso: no vale la pena molestar por esto.
  }
}

function recordar() {
  const consulta = texto.value.trim();
  if (!consulta) return;
  recientes.value = [
    consulta,
    ...recientes.value.filter((r) => r !== consulta),
  ].slice(0, CUANTAS_RECIENTES);
  guardarRecientes();
}

function olvidar(i: number) {
  recientes.value.splice(i, 1);
  guardarRecientes();
}

// --- presentacion ------------------------------------------------------------

// Una insignia de color por familia de archivo. Se reconoce el tipo antes de
// leer el nombre, que es justo lo que hace falta al repasar una lista larga.
const FAMILIAS: { exts: string[]; color: string }[] = [
  { exts: ["ai", "eps", "svg", "cdr", "dxf", "dwg"], color: "#a450ee" },
  { exts: ["pdf"], color: "#c2444a" },
  { exts: ["xls", "xlsx", "ods", "csv"], color: "#2c8a5b" },
  { exts: ["doc", "docx", "odt", "rtf", "txt", "md"], color: "#4661c4" },
  { exts: ["ppt", "pptx", "odp"], color: "#c4703d" },
  { exts: ["jpg", "jpeg", "png", "gif", "webp", "bmp", "tif", "tiff", "psd", "heic"], color: "#3d7fc4" },
  { exts: ["mp4", "mov", "mkv", "avi", "wmv", "webm", "m4v"], color: "#8a5ac4" },
  { exts: ["mp3", "wav", "flac", "aac", "ogg", "m4a"], color: "#3da9a0" },
  { exts: ["zip", "rar", "7z", "tar", "gz"], color: "#7a7286" },
];

function insignia(r: any): { texto: string; color: string } {
  const ext = (r.name.split(".").pop() || "").toLowerCase();
  const f = FAMILIAS.find((x) => x.exts.includes(ext));
  return {
    texto: ext.slice(0, 4) || "?",
    color: f ? f.color : "#7a7286",
  };
}

function carpetaDe(ruta: string): string {
  const p = ruta.substring(0, ruta.lastIndexOf("/"));
  return p || "/";
}
</script>

<style>
.buscador-fuera {
  position: fixed;
  inset: 0;
  z-index: 9998;
}

/* El CSS del proyecto original impone "border-radius: 0 !important" a los
   hijos directos de #search, y eso aplastaba los redondeos. Estos selectores
   llevan dos identificadores, asi que ganan por especificidad. */
#search.active > #input,
#search > #input {
  border-radius: 999px !important;
  height: 2.9em;
  padding: 0 0.5em 0 1em;
  background: var(--surfaceSecondary);
  border: 1px solid var(--divider);
  border-bottom: 1px solid var(--divider);
  box-shadow: none;
}

/* Un poco mas ancho que antes: con los filtros y los resultados, 34em
   apretaba de mas. */
#search.active {
  max-width: 40em;
}

#search.active > #result {
  border-radius: 14px !important;
  border: 1px solid var(--divider);
  box-shadow: 0 14px 34px -14px rgba(40, 20, 90, 0.4);
  background: var(--surfacePrimary);
}

.buscador-lupa {
  flex: none;
  color: var(--textSecondary);
  font-size: 1.25em !important;
  margin-right: 0.55em;
}

.buscador-cerrar {
  flex: none;
  margin-left: 0.25em;
}

.m-barra:focus-within,
#search.active > #input:focus-within {
  border-color: var(--icon-blue);
}

.buscador-lista {
  list-style: none;
  margin: 0;
  padding: 0.3em 0;
}

.buscador-lista li a {
  display: flex;
  align-items: center;
  gap: 0.7em;
  padding: 0.5em 1em;
  cursor: pointer;
  color: var(--textPrimary);
}

.buscador-lista li a:hover {
  background: var(--surfaceSecondary);
}

/* Insignia de tipo: color por familia, texto en mayusculas pequenas. */
.buscador-insignia {
  flex: none;
  min-width: 2.4em;
  text-align: center;
  font-size: 0.62rem;
  font-weight: 700;
  letter-spacing: 0.04em;
  text-transform: uppercase;
  color: #fff;
  border-radius: 3px;
  padding: 0.28em 0.4em;
  font-family: inherit;
}

.buscador-carpeta {
  flex: none;
  color: var(--icon-blue);
  font-size: 1.35em !important;
  width: 2.4em;
  text-align: center;
}

.buscador-reloj {
  flex: none;
  color: var(--textSecondary);
  font-size: 1.2em !important;
}

.buscador-nombre {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.buscador-donde {
  color: var(--textSecondary);
  font-size: 0.78rem;
  max-width: 42%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.buscador-olvidar {
  opacity: 0.45;
  font-size: 1em !important;
}

.buscador-olvidar:hover {
  opacity: 1;
}

.buscador-aviso {
  color: var(--textSecondary);
  padding: 1.5em 1em;
  text-align: center;
}

.buscador-pie {
  border-top: 1px solid var(--divider);
  padding: 0.6em 1em;
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 1em;
  font-size: 0.78rem;
  color: var(--textSecondary);
}

.buscador-tiempo {
  font-variant-numeric: tabular-nums;
}

.buscador-pie a {
  color: var(--icon-blue);
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  gap: 0.3em;
  white-space: nowrap;
}

.buscador-pie .material-icons {
  font-size: 1.05em;
}
</style>
