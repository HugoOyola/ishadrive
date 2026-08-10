<!--
  ishadrive: Recientes, Destacados y Resultados de busqueda.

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
    <file-listing v-else-if="listo" />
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
import { onMounted, onUnmounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { useRoute } from "vue-router";
import { fetchJSON, StatusError } from "@/api/utils";
import { useFileStore } from "@/stores/file";
import { useLayoutStore } from "@/stores/layout";
import FileListing from "@/views/files/FileListing.vue";
import Errors from "@/views/Errors.vue";

const props = defineProps<{ modo: "recientes" | "favoritos" | "buscar" }>();

const { t } = useI18n();
const route = useRoute();
const fileStore = useFileStore();
const layoutStore = useLayoutStore();

const listo = ref(false);
const error = ref<StatusError | null>(null);

function direccion(): string {
  if (props.modo === "favoritos") return "/api/favoritos";
  if (props.modo === "recientes") return "/api/recientes?limite=100";

  const p = new URLSearchParams();
  p.set("q", (route.query.q as string) || "");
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
