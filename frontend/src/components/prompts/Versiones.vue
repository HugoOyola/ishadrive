<!--
  ishadrive-files: historial de versiones de un archivo.

  Cada vez que alguien guarda encima de un archivo, el contenido anterior se
  aparta. Aqui se ve esa lista, se descarga cualquier punto anterior y se
  vuelve a el.
-->
<template>
  <div class="card floating">
    <div class="card-title">
      <h2>Historial de versiones</h2>
    </div>

    <div class="card-content">
      <p class="break-word versiones-archivo">{{ nombre }}</p>

      <p v-if="cargando" class="versiones-aviso">Cargando…</p>

      <p v-else-if="error" class="versiones-error">{{ error }}</p>

      <div v-else-if="!versiones.length" class="versiones-aviso">
        <p>Este archivo todavía no tiene versiones anteriores.</p>
        <p class="versiones-nota">
          La próxima vez que alguien guarde encima, se apartará una copia de
          cómo está ahora y aparecerá aquí.
        </p>
      </div>

      <table v-else class="versiones-tabla">
        <tbody>
          <tr v-for="v in versiones" :key="v.id">
            <td>
              <div class="versiones-fecha">{{ cuando(v.fecha) }}</div>
              <div class="versiones-peso">{{ peso(v.tamano) }}</div>
            </td>
            <td class="versiones-acciones">
              <button
                class="action"
                title="Descargar esta versión"
                :disabled="ocupado"
                @click="descargar(v)"
              >
                <i class="material-icons">file_download</i>
              </button>
              <button
                class="action"
                title="Volver a esta versión"
                :disabled="ocupado"
                @click="restaurar(v)"
              >
                <i class="material-icons">restore</i>
              </button>
            </td>
          </tr>
        </tbody>
      </table>

      <p v-if="versiones.length" class="versiones-nota">
        Se conservan las 15 últimas versiones durante 30 días. Volver a una
        versión no borra nada: lo que hay ahora se guarda también.
      </p>
    </div>

    <div class="card-action">
      <button class="button button--flat" @click="layoutStore.closeHovers()">
        Cerrar
      </button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onActivated, ref } from "vue";
import { fetchJSON, fetchURL } from "@/api/utils";
import { useFileStore } from "@/stores/file";
import { useLayoutStore } from "@/stores/layout";

interface Version {
  id: string;
  fecha: string;
  tamano: number;
}

const fileStore = useFileStore();
const layoutStore = useLayoutStore();

const versiones = ref<Version[]>([]);
const cargando = ref(true);
const ocupado = ref(false);
const error = ref<string | null>(null);

// El menu solo ofrece esto con un elemento marcado, asi que basta con mirar
// el primero de la seleccion.
const ruta = computed<string>(() => {
  const req: any = fileStore.req;
  if (!req) return "";
  if (!req.items) return req.path ?? "";
  return req.items[fileStore.selected[0]]?.path ?? "";
});

const nombre = computed(() => ruta.value.split("/").pop() || "");

async function cargar() {
  cargando.value = true;
  error.value = null;
  try {
    versiones.value = await fetchJSON<Version[]>(
      `/api/versiones?ruta=${encodeURIComponent(ruta.value)}`,
      {}
    );
  } catch (e: any) {
    error.value = e?.message || "No se pudo leer el historial.";
  } finally {
    cargando.value = false;
  }
}

async function descargar(v: Version) {
  ocupado.value = true;
  try {
    const res = await fetchURL(
      `/api/versiones/contenido?ruta=${encodeURIComponent(ruta.value)}&id=${v.id}`,
      {}
    );
    const blob = await res.blob();
    const enlace = document.createElement("a");
    enlace.href = URL.createObjectURL(blob);
    enlace.download = `${sello(v.fecha)} ${nombre.value}`;
    enlace.click();
    URL.revokeObjectURL(enlace.href);
  } catch (e: any) {
    error.value = e?.message || "No se pudo descargar.";
  } finally {
    ocupado.value = false;
  }
}

async function restaurar(v: Version) {
  if (
    !confirm(
      `¿Volver a la versión del ${cuando(v.fecha)}?\n\n` +
        `El contenido actual no se pierde: se guarda como una versión más.`
    )
  ) {
    return;
  }

  ocupado.value = true;
  try {
    await fetchURL("/api/versiones/restaurar", {
      method: "POST",
      body: JSON.stringify({ ruta: ruta.value, id: v.id }),
    });
    // La miniatura y el tamano que se ven en el listado ya no valen.
    fileStore.reload = true;
    layoutStore.closeHovers();
  } catch (e: any) {
    error.value = e?.message || "No se pudo restaurar.";
  } finally {
    ocupado.value = false;
  }
}

function cuando(fecha: string): string {
  return new Date(fecha).toLocaleString("es-MX", {
    day: "numeric",
    month: "long",
    year: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

// Para el nombre del archivo descargado: ordena bien y no lleva caracteres
// que molesten en Windows.
function sello(fecha: string): string {
  const d = new Date(fecha);
  const dos = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${dos(d.getMonth() + 1)}-${dos(d.getDate())} ${dos(
    d.getHours()
  )}h${dos(d.getMinutes())}`;
}

function peso(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const unidades = ["KB", "MB", "GB"];
  let valor = bytes / 1024;
  let i = 0;
  while (valor >= 1024 && i < unidades.length - 1) {
    valor /= 1024;
    i++;
  }
  return `${valor.toFixed(valor < 10 ? 1 : 0)} ${unidades[i]}`;
}

// El componente vive dentro de un keep-alive: al volver a abrirlo no se monta
// otra vez, asi que hay que recargar aqui y no en onMounted.
onActivated(cargar);
</script>

<style>
.versiones-archivo {
  color: var(--textSecondary);
  margin-bottom: 1em;
}

.versiones-tabla {
  width: 100%;
  border-collapse: collapse;
}

.versiones-tabla td {
  padding: 0.5em 0;
  border-bottom: 1px solid var(--divider);
}

.versiones-fecha {
  font-weight: 500;
}

.versiones-peso {
  font-size: 0.85em;
  color: var(--textSecondary);
}

.versiones-acciones {
  white-space: nowrap;
  text-align: right;
  width: 1%;
}

.versiones-aviso {
  color: var(--textSecondary);
  padding: 0.5em 0;
}

.versiones-nota {
  font-size: 0.85em;
  color: var(--textSecondary);
  margin-top: 1em;
}

.versiones-error {
  color: var(--red);
}
</style>
