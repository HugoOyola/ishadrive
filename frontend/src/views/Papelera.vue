<!--
  ishadrive-files: papelera.

  Lo que se borra se aparta 30 dias en lugar de eliminarse. Aqui se ve, se
  recupera o se tira definitivamente.
-->
<template>
  <div>
    <header-bar showMenu showLogo>
      <template #actions>
        <action
          v-if="elementos.length"
          icon="delete_forever"
          :label="'Vaciar papelera'"
          @action="confirmarVaciado = true"
        />
      </template>
    </header-bar>

    <div class="card">
      <div class="card-title">
        <h2>Papelera</h2>
      </div>

      <div class="card-content">
        <p v-if="cargando" class="papelera-vacia">Cargando…</p>

        <p v-else-if="error" class="papelera-error">{{ error }}</p>

        <div v-else-if="!elementos.length" class="papelera-vacia">
          <i class="material-icons">delete_outline</i>
          <p>La papelera está vacía.</p>
          <p class="papelera-nota">
            Lo que borres aparecerá aquí y podrás recuperarlo durante 30 días.
          </p>
        </div>

        <table v-else class="papelera-tabla">
          <thead>
            <tr>
              <th></th>
              <th>Nombre</th>
              <th>Estaba en</th>
              <th>Borrado</th>
              <th>Le quedan</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="e in elementos" :key="e.id">
              <td>
                <i class="material-icons papelera-icono">
                  {{ e.esDirectorio ? "folder" : "insert_drive_file" }}
                </i>
              </td>
              <td class="papelera-nombre">{{ e.nombre }}</td>
              <td class="papelera-origen">{{ carpetaDe(e.origen) }}</td>
              <td>{{ cuando(e.borrado) }}</td>
              <td :class="{ 'papelera-urgente': e.diasRestantes <= 3 }">
                {{ e.diasRestantes }} días
              </td>
              <td class="papelera-acciones">
                <button
                  class="action"
                  title="Restaurar"
                  @click="restaurar(e)"
                  :disabled="ocupado"
                >
                  <i class="material-icons">restore</i>
                </button>
                <button
                  class="action"
                  title="Borrar definitivamente"
                  @click="borrarDefinitivo(e)"
                  :disabled="ocupado"
                >
                  <i class="material-icons">delete_forever</i>
                </button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <div v-if="confirmarVaciado" class="overlay" @click="confirmarVaciado = false"></div>
    <div v-if="confirmarVaciado" class="card floating">
      <div class="card-title"><h2>Vaciar la papelera</h2></div>
      <div class="card-content">
        <p>
          Se eliminarán {{ elementos.length }} elementos de forma definitiva.
          Esto no se puede deshacer.
        </p>
      </div>
      <div class="card-action">
        <button class="button button--flat" @click="confirmarVaciado = false">
          Cancelar
        </button>
        <button class="button button--flat" @click="vaciar">
          Vaciar
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from "vue";
import { fetchJSON, fetchURL } from "@/api/utils";
import HeaderBar from "@/components/header/HeaderBar.vue";
import Action from "@/components/header/Action.vue";

interface Elemento {
  id: string;
  nombre: string;
  origen: string;
  borrado: string;
  tamano: number;
  esDirectorio: boolean;
  diasRestantes: number;
}

const elementos = ref<Elemento[]>([]);
const cargando = ref(true);
const ocupado = ref(false);
const error = ref<string | null>(null);
const confirmarVaciado = ref(false);

async function cargar() {
  cargando.value = true;
  error.value = null;
  try {
    elementos.value = await fetchJSON<Elemento[]>("/api/papelera", {});
  } catch (e: any) {
    error.value = e?.message || "No se pudo leer la papelera.";
  } finally {
    cargando.value = false;
  }
}

async function restaurar(e: Elemento) {
  ocupado.value = true;
  try {
    await fetchURL("/api/papelera/restaurar", {
      method: "POST",
      body: JSON.stringify({ id: e.id }),
    });
    await cargar();
  } catch (err: any) {
    error.value = err?.message || "No se pudo restaurar.";
  } finally {
    ocupado.value = false;
  }
}

async function borrarDefinitivo(e: Elemento) {
  if (!confirm(`¿Borrar "${e.nombre}" definitivamente? No se podrá recuperar.`)) {
    return;
  }
  ocupado.value = true;
  try {
    await fetchURL(`/api/papelera?id=${encodeURIComponent(e.id)}`, {
      method: "DELETE",
    });
    await cargar();
  } catch (err: any) {
    error.value = err?.message || "No se pudo borrar.";
  } finally {
    ocupado.value = false;
  }
}

async function vaciar() {
  confirmarVaciado.value = false;
  ocupado.value = true;
  try {
    await fetchURL("/api/papelera", { method: "DELETE" });
    await cargar();
  } catch (err: any) {
    error.value = err?.message || "No se pudo vaciar.";
  } finally {
    ocupado.value = false;
  }
}

function carpetaDe(origen: string): string {
  if (!origen) return "—";
  const p = origen.substring(0, origen.lastIndexOf("/"));
  return p || "/";
}

function cuando(fecha: string): string {
  const d = new Date(fecha);
  const horas = (Date.now() - d.getTime()) / 3600000;
  if (horas < 1) return "hace un momento";
  if (horas < 24) return `hace ${Math.floor(horas)} h`;
  return d.toLocaleDateString();
}

onMounted(cargar);
</script>

<style>
.papelera-tabla {
  width: 100%;
  border-collapse: collapse;
}

.papelera-tabla th {
  text-align: left;
  font-weight: 500;
  color: var(--textSecondary);
  padding: 0.5em 0.75em;
  border-bottom: 1px solid var(--divider);
}

.papelera-tabla td {
  padding: 0.6em 0.75em;
  border-bottom: 1px solid var(--divider);
}

.papelera-icono {
  color: var(--icon-blue);
  vertical-align: middle;
}

.papelera-nombre {
  font-weight: 500;
  word-break: break-word;
}

.papelera-origen {
  color: var(--textSecondary);
  font-size: 0.9em;
  word-break: break-word;
}

.papelera-urgente {
  color: var(--red);
  font-weight: 500;
}

.papelera-acciones {
  white-space: nowrap;
  text-align: right;
}

.papelera-vacia {
  text-align: center;
  color: var(--textSecondary);
  padding: 2.5em 1em;
}

.papelera-vacia .material-icons {
  font-size: 3em;
  opacity: 0.4;
}

.papelera-nota {
  font-size: 0.9em;
  opacity: 0.8;
}

.papelera-error {
  color: var(--red);
  padding: 1em;
}
</style>
