<!--
  ishadrive-files: Recientes, Destacados y Resultados de busqueda.

  No dibujan nada propio. Piden su lista al servidor -que la devuelve con la
  misma forma que una carpeta- y se la entregan al listado de siempre. Asi
  heredan tarjetas, miniaturas, seleccion, menu del clic derecho y cualquier
  cosa que se anada en el futuro, sin duplicar nada.

  Es como funciona Drive: Reciente, Destacados y los resultados de buscar son
  la misma vista de archivos, solo que con otro contenido.
-->
<template>
  <div>
    <errors v-if="error" :errorCode="error.status" />

    <template v-else-if="listo">
      <!-- Encabezado propio de la busqueda: permite afinar el filtro sin
           volver a abrir el buscador, que es lo que uno quiere hacer justo
           despues de ver demasiados resultados. -->
      <div v-if="modo === 'buscar'" class="resultados-cabecera">
        <h2 class="resultados-titulo">
          Resultados de búsqueda
          <span v-if="consulta" class="resultados-consulta">{{ consulta }}</span>
        </h2>

        <filtros-busqueda
          v-model:tipo="tipoActual"
          v-model:cuando="cuandoActual"
          en-pagina
        />

        <p class="resultados-cuenta">
          {{ total }} {{ total === 1 ? "resultado" : "resultados" }}
          <template v-if="total >= 200">
            · se muestran los 200 más relevantes
          </template>
        </p>
      </div>

      <file-listing />
    </template>

    <div v-else>
      <h2 class="message delayed">
        <div class="spinner">
          <div class="bounce1"></div>
          <div class="bounce2"></div>
          <div class="bounce3"></div>
        </div>
        <span>{{ t("files.loading") }}</span>
      </h2>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { useRoute, useRouter } from "vue-router";
import { fetchJSON, StatusError } from "@/api/utils";
import { useFileStore } from "@/stores/file";
import { useLayoutStore } from "@/stores/layout";
import FileListing from "@/views/files/FileListing.vue";
import FiltrosBusqueda from "@/components/FiltrosBusqueda.vue";
import Errors from "@/views/Errors.vue";

const props = defineProps<{ modo: "recientes" | "favoritos" | "buscar" }>();

const { t } = useI18n();
const route = useRoute();
const router = useRouter();
const fileStore = useFileStore();
const layoutStore = useLayoutStore();

const listo = ref(false);
const error = ref<StatusError | null>(null);
const total = ref(0);

const consulta = computed(() => (route.query.q as string) || "");

// Los filtros de la pagina viven en la direccion, no en una variable: asi
// compartir el enlace de una busqueda comparte tambien sus filtros, y el
// boton de atras del navegador funciona como se espera.
const tipoActual = computed({
  get: () => (route.query.tipo as string) || "",
  set: (v: string) => cambiarFiltro("tipo", v),
});

const cuandoActual = computed({
  get: () => (route.query.cuando as string) || "",
  set: (v: string) => cambiarFiltro("cuando", v),
});

function cambiarFiltro(cual: string, valor: string) {
  const q: Record<string, string | undefined> = { ...(route.query as any) };
  q[cual] = valor || undefined;
  router.replace({ path: "/buscar", query: q });
}

function direccion(): string {
  if (props.modo === "favoritos") return "/api/favoritos";
  if (props.modo === "recientes") return "/api/recientes?limite=100";

  const p = new URLSearchParams();
  p.set("q", consulta.value);
  if (route.query.tipo) p.set("tipo", route.query.tipo as string);
  if (route.query.cuando) p.set("cuando", route.query.cuando as string);
  return `/api/buscar?${p.toString()}`;
}

async function cargar() {
  listo.value = false;
  error.value = null;
  layoutStore.loading = true;
  fileStore.selected = [];
  fileStore.multiple = false;

  try {
    const res = await fetchJSON<any>(direccion(), {});

    // La capa de API del proyecto anade a cada elemento un indice y una url,
    // y al pedir los datos directamente nos los saltamos. Sin el indice, la
    // seleccion los considera a todos el mismo y marcar uno marca todos.
    //
    // La url se arma desde la ruta real de cada archivo, no desde la carpeta
    // padre: aqui cada uno vive en un sitio distinto. Se le anade de donde
    // venimos, para poder volver al cerrarlo.
    res.url = "/files/";
    res.items = (res.items || []).map((item: any, index: number) => {
      item.index = index;
      item.url =
        "/files" +
        encodeURI(item.path) +
        (item.isDir ? "/" : "") +
        `?desde=${props.modo}`;
      return item;
    });

    total.value = res.items.length;
    fileStore.updateRequest(res);
    listo.value = true;
  } catch (e: any) {
    error.value = e;
  } finally {
    layoutStore.loading = false;
  }
}

// El listado avisa cuando algo cambio -al borrar, al renombrar- y aqui hay
// que recargar, porque nuestra lista no sale de una carpeta real.
watch(
  () => fileStore.reload,
  (v) => {
    if (v) {
      fileStore.reload = false;
      cargar();
    }
  }
);

watch(() => props.modo, cargar);

// Al buscar otra cosa cambia solo la consulta, no la ruta: sin esto la lista
// se quedaria mostrando los resultados anteriores.
watch(() => route.query, cargar, { deep: true });

onMounted(() => {
  fileStore.isFiles = true;
  cargar();
});

onUnmounted(() => {
  fileStore.isFiles = false;
});
</script>

<style>
.resultados-cabecera {
  padding: 0.5em 0 1.1em;
  display: flex;
  flex-direction: column;
  gap: 0.75em;
}

.resultados-titulo {
  margin: 0;
  font-size: 1.5rem;
  font-weight: 500;
  color: var(--textPrimary);
  display: flex;
  align-items: baseline;
  gap: 0.5em;
  flex-wrap: wrap;
}

.resultados-consulta {
  font-size: 1rem;
  font-weight: 400;
  color: var(--textSecondary);
}

.resultados-consulta::before {
  content: "«";
}

.resultados-consulta::after {
  content: "»";
}

.resultados-cuenta {
  margin: 0;
  font-size: 0.82rem;
  color: var(--textSecondary);
}
</style>
