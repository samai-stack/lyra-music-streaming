// Мост между страницей и main-процессом: только узкий набор операций, без доступа к Node.
const { contextBridge, ipcRenderer } = require("electron");

contextBridge.exposeInMainWorld("lyra", {
  isDesktop: true,
  offline: {
    download: (args) => ipcRenderer.invoke("offline:download", args),
    list: () => ipcRenderer.invoke("offline:list"),
    remove: (trackId) => ipcRenderer.invoke("offline:remove", trackId),
    read: (trackId) => ipcRenderer.invoke("offline:read", trackId),
    markRevoked: (trackId) => ipcRenderer.invoke("offline:revoke", trackId),
  },
  events: {
    push: (events) => ipcRenderer.invoke("events:push", events),
    peek: (limit) => ipcRenderer.invoke("events:peek", limit),
    ack: (ids) => ipcRenderer.invoke("events:ack", ids),
  },
});
