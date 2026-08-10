<!--
  ishadrive-files: los filtros del buscador.

  Se usan en dos sitios -el desplegable de la barra y la pagina de resultados-
  y tienen que ser identicos: mismos tipos, mismos iconos, mismos colores. Por
  eso viven aqui y no duplicados en cada pantalla.

  Los colores son los mismos que llevan las insignias de los resultados, para
  que el filtro y lo filtrado se reconozcan igual.
-->
<template>
  <div class="buscador-filtros" :class="{ 'en-pagina': enPagina }" @click.stop>
    <!-- Tipo -->
    <div class="buscador-menu">
      <button
        class="buscador-chip"
        :class="{ activo: tipo !== '' }"
        :aria-expanded="menuTipo"
        @click="alternar('tipo', $event)"
      >
        <i
          v-if="tipoActual.icono"
          class="material-icons buscador-chip-icono"
          :style="{ color: tipoActual.color }"
          >{{ tipoActual.icono }}</i
        >
        {{ tipoActual.nombre }}
        <i class="material-icons buscador-flecha">arrow_drop_down</i>
      </button>

      <ul v-if="menuTipo" class="buscador-opciones" :style="posMenu">
        <li v-for="t in TIPOS" :key="t.valor">
          <button @click="elegirTipo(t.valor)">
            <i class="material-icons" :style="{ color: t.color }">{{
              t.icono || "apps"
            }}</i>
            <span>{{ t.enMenu || t.nombre }}</span>
            <i v-if="tipo === t.valor" class="material-icons buscador-palomita"
              >check</i
            >
          </button>
        </li>
      </ul>
    </div>

    <!-- Modificado -->
    <div class="buscador-menu">
      <button
        class="buscador-chip"
        :class="{ activo: cuando !== '' }"
        :aria-expanded="menuFecha"
        @click="alternar('fecha', $event)"
      >
        {{ fechaActual.nombre }}
        <i class="material-icons buscador-flecha">arrow_drop_down</i>
      </button>

      <ul v-if="menuFecha" class="buscador-opciones" :style="posMenu">
        <li v-for="f in FECHAS" :key="f.valor">
          <button @click="elegirFecha(f.valor)">
            <i class="material-icons">{{ f.icono }}</i>
            <span>{{ f.enMenu || f.nombre }}</span>
            <i v-if="cuando === f.valor" class="material-icons buscador-palomita"
              >check</i
            >
          </button>
        </li>
      </ul>
    </div>

    <button
      v-if="tipo || cuando"
      class="buscador-limpiar"
      @click="elegirTipo(''); elegirFecha('')"
    >
      Quitar filtros
    </button>
  </div>
</template>

<script setup lang="ts">
import { computed, ref } from "vue";

// El orden es el de uso: en el taller se busca un vector mucho mas a menudo
// que una hoja de calculo.
export interface OpcionFiltro {
  valor: string;
  nombre: string;
  enMenu?: string;
  icono: string;
  color?: string;
}

const TIPOS: OpcionFiltro[] = [
  // El vacio se muestra distinto segun donde: en el boton es la etiqueta del
  // filtro, dentro del menu es la opcion para quitarlo.
  { valor: "", nombre: "Tipo", enMenu: "Todos los tipos", icono: "", color: "" },
  { valor: "carpeta", nombre: "Carpetas", icono: "folder", color: "#5841c4" },
  { valor: "vector", nombre: "Vectores", icono: "brush", color: "#a450ee" },
  { valor: "pdf", nombre: "PDF", icono: "picture_as_pdf", color: "#c2444a" },
  { valor: "imagen", nombre: "Imágenes", icono: "image", color: "#3d7fc4" },
  { valor: "hoja", nombre: "Hojas de cálculo", icono: "table_chart", color: "#2c8a5b" },
  { valor: "documento", nombre: "Documentos", icono: "description", color: "#4661c4" },
  { valor: "diapositiva", nombre: "Presentaciones", icono: "slideshow", color: "#c4703d" },
  { valor: "video", nombre: "Videos", icono: "movie", color: "#8a5ac4" },
  { valor: "audio", nombre: "Audio", icono: "volume_up", color: "#3da9a0" },
  { valor: "comprimido", nombre: "Comprimidos", icono: "folder_zip", color: "#7a7286" },
];

const FECHAS: OpcionFiltro[] = [
  { valor: "", nombre: "Modificado", enMenu: "Cuando sea", icono: "schedule" },
  { valor: "hoy", nombre: "Hoy", icono: "today" },
  { valor: "semana", nombre: "Última semana", icono: "date_range" },
  { valor: "mes", nombre: "Último mes", icono: "calendar_month" },
  { valor: "ano", nombre: "Último año", icono: "event" },
];

const props = withDefaults(
  defineProps<{ tipo: string; cuando: string; enPagina?: boolean }>(),
  { enPagina: false }
);

const emit = defineEmits<{
  (e: "update:tipo", v: string): void;
  (e: "update:cuando", v: string): void;
}>();

const menuTipo = ref(false);
const menuFecha = ref(false);
const posMenu = ref<Record<string, string>>({ top: "0px", left: "0px" });

const tipoActual = computed(
  () => TIPOS.find((t) => t.valor === props.tipo) ?? TIPOS[0]
);
const fechaActual = computed(
  () => FECHAS.find((f) => f.valor === props.cuando) ?? FECHAS[0]
);

// El panel de resultados tiene su propio desplazamiento, y un menu colocado
// dentro no puede salirse de el: se recortaba a la cuarta opcion y aparecia
// una segunda barra. Se coloca respecto a la ventana, calculando desde el
// boton que lo abre.
function alternar(cual: "tipo" | "fecha", ev: Event) {
  const boton = (ev.currentTarget as HTMLElement).getBoundingClientRect();
  posMenu.value = {
    top: `${Math.round(boton.bottom + 6)}px`,
    left: `${Math.round(boton.left)}px`,
  };
  if (cual === "tipo") {
    menuTipo.value = !menuTipo.value;
    menuFecha.value = false;
  } else {
    menuFecha.value = !menuFecha.value;
    menuTipo.value = false;
  }
}

function elegirTipo(v: string) {
  menuTipo.value = false;
  emit("update:tipo", v);
}

function elegirFecha(v: string) {
  menuFecha.value = false;
  emit("update:cuando", v);
}

function cerrar() {
  menuTipo.value = false;
  menuFecha.value = false;
}

defineExpose({ cerrar });
</script>

<style>
.buscador-filtros {
  display: flex;
  gap: 0.35em;
  flex-wrap: wrap;
  align-items: center;
  padding: 0.85em 1em 0.7em;
  border-bottom: 1px solid var(--divider);
}

/* En la pagina de resultados no hay panel que separar, asi que sobra la
   linea de abajo y el relleno lateral lo pone la propia pagina. */
.buscador-filtros.en-pagina {
  border-bottom: none;
  padding: 0 0 0.2em;
}

.buscador-menu {
  position: relative;
}

.buscador-chip {
  display: inline-flex;
  align-items: center;
  gap: 0.35em;
  border: 1px solid var(--divider);
  border-radius: 999px;
  padding: 0.3em 0.75em;
  background: transparent;
  color: var(--textPrimary);
  font-size: 0.8rem;
  font-weight: 500;
  white-space: nowrap;
  cursor: pointer;
  transition:
    background 0.15s ease,
    border-color 0.15s ease,
    color 0.15s ease;
}

.buscador-chip:hover {
  border-color: var(--icon-blue);
}

.buscador-chip.activo {
  background: var(--icon-blue);
  border-color: var(--icon-blue);
  color: #fff;
}

.buscador-chip:focus-visible {
  outline: 2px solid var(--icon-violet);
  outline-offset: 2px;
}

.buscador-chip-icono {
  font-size: 1.05em !important;
  margin-right: 0.1em;
}

.buscador-flecha {
  font-size: 1.15em !important;
  margin: 0 -0.35em 0 0.1em;
  opacity: 0.75;
}

.buscador-chip.activo .buscador-chip-icono {
  color: #fff !important;
}

.buscador-opciones {
  position: fixed;
  z-index: 10000;
  min-width: 13.5em;
  max-height: 60vh;
  overflow-y: auto;
  list-style: none;
  margin: 0;
  padding: 0.3em 0;
  background: var(--surfacePrimary);
  border: 1px solid var(--divider);
  border-radius: 10px;
  box-shadow: 0 10px 26px -10px rgba(40, 20, 90, 0.45);
}

.buscador-opciones li button {
  display: flex;
  align-items: center;
  gap: 0.7em;
  width: 100%;
  border: 0;
  background: transparent;
  padding: 0.5em 0.9em;
  font-size: 0.85rem;
  color: var(--textPrimary);
  cursor: pointer;
  text-align: left;
}

.buscador-opciones li button:hover {
  background: var(--surfaceSecondary);
}

.buscador-opciones li button span {
  flex: 1;
  white-space: nowrap;
}

.buscador-opciones .material-icons {
  font-size: 1.15em !important;
  color: var(--textSecondary);
}

.buscador-palomita {
  color: var(--icon-blue) !important;
  font-size: 1em !important;
}

.buscador-limpiar {
  border: 0;
  background: transparent;
  color: var(--icon-blue);
  font-size: 0.78rem;
  font-weight: 500;
  cursor: pointer;
  margin-left: auto;
  white-space: nowrap;
}

.buscador-filtros.en-pagina .buscador-limpiar {
  margin-left: 0.4em;
}
</style>
