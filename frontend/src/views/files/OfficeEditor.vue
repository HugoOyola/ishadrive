<!--
  ishadrive-files: edicion de documentos y hojas de calculo con OnlyOffice.

  Al abrir un archivo de Office, pedimos al servidor la configuracion de la
  sesion de edicion, cargamos el editor y lo montamos aqui. A partir de ahi el
  guardado lo gestiona el propio servidor de documentos, que nos avisa cuando
  hay cambios que escribir.
-->
<template>
  <div id="office-editor">
    <header-bar>
      <action icon="close" :label="t('buttons.close')" @action="cerrar" />
      <title>{{ nombre }}</title>
      <!-- ishadrive-files: guardar a peticion. OnlyOffice guarda solo unos
           segundos despues del ultimo cambio, pero la gente espera el boton. -->
      <action
        v-if="clave && authStore.user?.perm.modify"
        :icon="iconoGuardar"
        :label="etiquetaGuardar"
        @action="guardar"
      />
      <template #actions>
        <action
          v-if="authStore.user?.perm.download"
          icon="file_download"
          :label="t('buttons.download')"
          @action="descargar"
        />
      </template>
    </header-bar>

    <div v-if="error" class="office-aviso">
      <i class="material-icons">error_outline</i>
      <p>{{ error }}</p>
    </div>

    <div v-else-if="cargando" class="office-aviso">
      <div class="spinner">
        <div class="bounce1"></div>
        <div class="bounce2"></div>
        <div class="bounce3"></div>
      </div>
      <p>{{ t("files.loading") }}</p>
    </div>

    <div id="office-lienzo"></div>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { useI18n } from "vue-i18n";
import { useRoute, useRouter } from "vue-router";

import { fetchJSON, fetchURL } from "@/api/utils";
import { files as api } from "@/api";
import { useAuthStore } from "@/stores/auth";
import { useFileStore } from "@/stores/file";
import HeaderBar from "@/components/header/HeaderBar.vue";
import Action from "@/components/header/Action.vue";

const { t } = useI18n();
const route = useRoute();
const router = useRouter();
const authStore = useAuthStore();
const fileStore = useFileStore();

const cargando = ref(true);
const error = ref<string | null>(null);
const nombre = ref("");
const clave = ref("");
const guardando = ref(false);
const recienGuardado = ref(false);

const iconoGuardar = computed(() => {
  if (guardando.value) return "hourglass_empty";
  if (recienGuardado.value) return "check";
  return "save";
});

// El estado lo indica el icono (reloj / palomita), no el texto: asi no
// dependemos de traducciones que el proyecto no trae.
const etiquetaGuardar = computed(() => t("buttons.save"));

// Devuelve la fecha de modificacion del archivo en disco.
async function fechaEnDisco(ruta: string): Promise<string> {
  const info = await fetchJSON<{ modified: string }>(
    `/api/resources${ruta}`,
    {}
  );
  return info.modified;
}

async function guardar() {
  if (guardando.value) return;
  guardando.value = true;
  try {
    const ruta = route.path.replace(/^\/files/, "") || "/";
    const antes = await fechaEnDisco(ruta);

    const r = await fetchJSON<{ guardado: boolean; sinCambios: boolean }>(
      "/api/office/save",
      { method: "POST", body: JSON.stringify({ key: clave.value }) }
    );

    // Pedirlo no es haberlo hecho: el servidor de documentos acepta la orden,
    // baja el documento y nos avisa despues. Hasta que el archivo no cambie en
    // disco, el guardado no ha terminado, y mostrar la palomita antes hace que
    // la gente cierre creyendo que ya estaba.
    if (!r.sinCambios) {
      const limite = Date.now() + 30000;
      let listo = false;
      while (Date.now() < limite) {
        await new Promise((r) => setTimeout(r, 700));
        try {
          if ((await fechaEnDisco(ruta)) !== antes) {
            listo = true;
            break;
          }
        } catch {
          // el archivo puede estar siendo reemplazado justo ahora
        }
      }
      if (!listo) {
        error.value =
          "El guardado esta tardando mas de lo normal. Espera un momento antes de cerrar.";
        return;
      }
    }

    recienGuardado.value = true;
    setTimeout(() => (recienGuardado.value = false), 3000);
  } catch (e: any) {
    error.value = e?.message || "No se pudo guardar.";
  } finally {
    guardando.value = false;
  }
}

let editor: any = null;

// El navegador solo debe cargar una vez el guion del servidor de documentos.
function cargarGuion(servidor: string): Promise<void> {
  return new Promise((resolver, rechazar) => {
    if ((window as any).DocsAPI) {
      resolver();
      return;
    }
    const s = document.createElement("script");
    s.src = servidor + "/web-apps/apps/api/documents/api.js";
    s.onload = () => resolver();
    s.onerror = () => rechazar(new Error("no se pudo cargar el editor"));
    document.head.appendChild(s);
  });
}

async function abrir() {
  try {
    // route.path llega ya codificado por el enrutador. Al mandarlo como
    // parametro hay que descodificarlo primero: codificarlo otra vez encima
    // hacia que el servidor buscara un archivo llamado literalmente
    // "el%20lugar%20donde%20vivo.docx". Solo se notaba con nombres que
    // llevan espacios o acentos, y por eso llevaba tanto tiempo escondido.
    const ruta = decodeURIComponent(route.path.replace(/^\/files/, "") || "/");
    nombre.value = ruta.split("/").pop() || "";

    const datos = await fetchJSON<{ config: any; serverUrl: string }>(
      `/api/office/config?path=${encodeURIComponent(ruta)}`,
      {}
    );

    clave.value = datos.config?.document?.key ?? "";

    await cargarGuion(datos.serverUrl);
    cargando.value = false;

    // El editor reemplaza el elemento por su propio marco, asi que hay que
    // darle uno propio cada vez.
    const lienzo = document.getElementById("office-lienzo");
    if (lienzo) {
      lienzo.innerHTML = '<div id="office-marco"></div>';
    }

    editor = new (window as any).DocsAPI.DocEditor("office-marco", {
      ...datos.config,
      width: "100%",
      height: "100%",
      events: {
        onError: (e: any) => {
          error.value = "El editor reporto un problema: " + JSON.stringify(e?.data ?? e);
        },
      },
    });
  } catch (e: any) {
    cargando.value = false;
    if (e?.status === 501) {
      error.value =
        "La edicion de documentos no esta configurada en este servidor.";
    } else {
      error.value = e?.message || "No se pudo abrir el documento.";
    }
  }
}

function cerrar() {
  // ishadrive-files: si se llego desde Recientes o Destacados, se vuelve alli.
  // Caer en la carpeta del archivo rompe el hilo de lo que estabas haciendo.
  const desde = route.query.desde;
  if (desde === "recientes") return router.push({ path: "/recientes" });
  if (desde === "favoritos") return router.push({ path: "/destacados" });

  const partes = route.path.split("/");
  partes.pop();
  router.push({ path: partes.join("/") || "/files/" });
}

function descargar() {
  api.download(null, fileStore.req!.path);
}

onMounted(abrir);

onBeforeUnmount(() => {
  // Sin esto, el editor deja procesos y conexiones abiertas al cambiar de vista.
  if (editor && typeof editor.destroyEditor === "function") {
    editor.destroyEditor();
  }
  editor = null;
});
</script>

<style>
#office-editor {
  display: flex;
  flex-direction: column;
  position: fixed;
  top: 0;
  left: 0;
  width: 100%;
  height: 100%;
  background: var(--background);
  z-index: 9999;
}

#office-lienzo,
#office-marco {
  flex: 1 1 auto;
  width: 100%;
  min-height: 0;
}

.office-aviso {
  flex: 1 1 auto;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 1em;
  color: var(--textSecondary);
  padding: 2em;
  text-align: center;
}

.office-aviso .material-icons {
  font-size: 3em;
  color: var(--red);
}
</style>
