// ishadrive-files: que archivos se abren con el editor de OnlyOffice.
//
// Esta lista debe coincidir con la del backend, en http/office.go. Se duplica
// a proposito: el frontend necesita decidir a que vista ir antes de preguntarle
// nada al servidor, y una llamada extra por cada archivo abierto no compensa.

const EXTENSIONES_OFFICE = new Set([
  // documentos
  ".doc", ".docx", ".docm", ".dot", ".dotx", ".odt", ".ott", ".rtf",
  ".fodt", ".epub",
  // hojas de calculo
  ".xls", ".xlsx", ".xlsm", ".xlt", ".xltx", ".ods", ".ots", ".fods",
  // presentaciones
  ".ppt", ".pptx", ".pps", ".ppsx", ".pot", ".potx", ".odp", ".otp",
  ".fodp",
]);

// El .txt y el .csv tambien los soporta OnlyOffice, pero se quedan con el
// editor de texto que ya trae files: es mas rapido para archivos sueltos y
// no necesita levantar una sesion de edicion completa.

export function esArchivoDeOffice(extension?: string): boolean {
  if (!extension) return false;
  return EXTENSIONES_OFFICE.has(extension.toLowerCase());
}
