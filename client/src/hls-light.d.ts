// hls.js/light — та же библиотека без субтитров, альтернативных дорожек и EME;
// у неё общий API с полной сборкой, а типы пакет публикует только для основной.
declare module "hls.js/light" {
  import Hls from "hls.js";
  export * from "hls.js";
  export default Hls;
}
