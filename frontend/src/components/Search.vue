<!--
  ishadrive: buscador.

  El del proyecto original obliga a escribir y pulsar Enter, y recorre el disco
  entero en cada consulta. Aqui se busca mientras se escribe contra el indice
  en memoria (ver http/indice.go), con filtros de tipo y de fecha y con las
  ultimas busquedas a mano, como en Drive.
-->
<template>
  <!-- Capa invisible para cerrar al hacer clic fuera. Va por debajo del
       panel y por encima de todo lo demas: no se ve, pero recoge el clic. -->
  <div v-if="active" class="buscador-fuera" @click="cerrar"></div>

  <div id="search" @click="abrir" v-bind:class="{ active }">
    <div id="input">
      <button
        v-if="active"
        class="action"
        @click="cerrar"
        aria-label="Cerrar"
        title="Cerrar"
      >
        <i class="material-icons">arrow_back</i>
      </button>
      <i v-else class="material-icons">search</i>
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
        v-if="active && texto"
        class="action"
        @click.stop="limpiar"
        aria-label="Borrar"
        title="Borrar"
      >
        <i class="material-icons">close</i>
      </button>
    </div>

    <div id="result" ref="panel">
      <div>
        <!-- Filtros, como los de Drive. No hay filtro de personas: aqui cada
             archivo no lleva dueno, asi que seria una lista vacia. -->
        <div class="buscador-filtros" @click.stop>
          <select v-model="tipo" class="buscador-chip">
            <option value="">Tipo</option>
            <option value="carpeta">Carpetas</option>
            <option value="vector">Vectores (.ai, .eps, .svg)</option>
            <option value="pdf">PDF</option>
            <option value="imagen">Imágenes</option>
            <option value="documento">Documentos</option>
            <option value="hoja">Hojas de cálculo</option>
            <option value="diapositiva">Presentaciones</option>
            <option value="video">Videos</option>
            <option value="audio">Audio</option>
            <option value="comprimido">Comprimidos</option>
          </select>

          <select v-model="cuando" class="buscador-chip">
            <option value="">Modificado</option>
            <option value="hoy">Hoy</option>
            <option value="semana">Última semana</option>
            <option value="mes">Último mes</option>
            <option value="ano">Último año</option>
          </select>

          <button
            v-if="tipo || cuando"
            class="buscador-quitar"
            @click="tipo = ''; cuando = ''"
          >
            Quitar filtros
          </button>
        </div>

        <!-- Sin nada escrito: las ultimas busquedas -->
        <ul v-if="!hayConsulta && recientes.length" class="buscador-lista">
          <li v-for="(r, i) in recientes" :key="i">
            <a @click="repetir(r)">
              <i class="material-icons">search</i>
              <span>{{ r }}</span>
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
              <i class="material-icons">{{ icono(r) }}</i>
              <span class="buscador-nombre">{{ r.name }}</span>
              <span class="buscador-donde">{{ carpetaDe(r.path) }}</span>
            </a>
          </li>
        </ul>

        <div v-if="hayConsulta && resultados.length" class="buscador-pie">
          <a @click="verTodos">
            Ver los {{ resultados.length }} resultados
            <i class="material-icons">arrow_forward</i>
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
const entrada = ref<HTMLInputElement | null>(null);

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
    return;
  }
  buscando.value = true;
  temporizador = setTimeout(buscar, 200);
});

async function buscar() {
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

const ICONOS: Record<string, string> = {
  ai: "brush",
  eps: "brush",
  svg: "brush",
  cdr: "brush",
  dxf: "brush",
  pdf: "picture_as_pdf",
  doc: "description",
  docx: "description",
  odt: "description",
  txt: "description",
  xls: "table_chart",
  xlsx: "table_chart",
  ods: "table_chart",
  csv: "table_chart",
  ppt: "slideshow",
  pptx: "slideshow",
  odp: "slideshow",
  jpg: "image",
  jpeg: "image",
  png: "image",
  gif: "image",
  webp: "image",
  psd: "image",
  mp4: "movie",
  mov: "movie",
  mkv: "movie",
  avi: "movie",
  mp3: "volume_up",
  wav: "volume_up",
  zip: "folder_zip",
  rar: "folder_zip",
};

function icono(r: any): string {
  if (r.isDir) return "folder";
  const ext = (r.name.split(".").pop() || "").toLowerCase();
  return ICONOS[ext] || "insert_drive_file";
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

.buscador-filtros {
  display: flex;
  gap: 0.5em;
  flex-wrap: wrap;
  padding: 0.75em 1em;
  border-bottom: 1px solid var(--divider);
}

.buscador-chip {
  appearance: none;
  border: 1px solid var(--divider);
  border-radius: 1em;
  padding: 0.35em 1.75em 0.35em 0.9em;
  background: transparent;
  color: var(--textPrimary);
  font-size: 0.9em;
  cursor: pointer;
  background-image: linear-gradient(45deg, transparent 50%, currentColor 50%),
    linear-gradient(135deg, currentColor 50%, transparent 50%);
  background-position: right 0.85em top 50%, right 0.6em top 50%;
  background-size: 0.3em 0.3em, 0.3em 0.3em;
  background-repeat: no-repeat;
}

.buscador-chip:focus {
  outline: none;
  border-color: var(--icon-blue);
}

.buscador-quitar {
  border: none;
  background: transparent;
  color: var(--icon-blue);
  cursor: pointer;
  font-size: 0.9em;
}

.buscador-lista {
  list-style: none;
  margin: 0;
  padding: 0.35em 0;
}

.buscador-lista li a {
  display: flex;
  align-items: center;
  gap: 0.75em;
  padding: 0.6em 1em;
  cursor: pointer;
  color: var(--textPrimary);
}

.buscador-lista li a:hover {
  background: var(--surfaceSecondary);
}

.buscador-lista .material-icons {
  color: var(--textSecondary);
  font-size: 1.25em;
}

.buscador-nombre {
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.buscador-donde {
  color: var(--textSecondary);
  font-size: 0.8em;
  max-width: 40%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.buscador-olvidar {
  opacity: 0.5;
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
  text-align: right;
}

.buscador-pie a {
  color: var(--icon-blue);
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  gap: 0.35em;
}

.buscador-pie .material-icons {
  font-size: 1.1em;
}
</style>
