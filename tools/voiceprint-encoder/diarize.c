#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "sherpa-onnx/c-api/c-api.h"

static const char *env_or(const char *name, const char *fallback) {
  const char *v = getenv(name);
  if (v && v[0] != '\0') {
    return v;
  }
  return fallback;
}

int main(int argc, char **argv) {
  if (argc < 2) {
    fprintf(stderr, "usage: %s <wav-path> (VOICEPRINT_MODEL and DIARIZE_SEGMENTATION_MODEL required)\n", argv[0]);
    return 2;
  }

  const char *embedding_model = getenv("VOICEPRINT_MODEL");
  const char *segmentation_model = getenv("DIARIZE_SEGMENTATION_MODEL");
  if (!embedding_model || embedding_model[0] == '\0') {
    fprintf(stderr, "VOICEPRINT_MODEL is not set\n");
    return 1;
  }
  if (!segmentation_model || segmentation_model[0] == '\0') {
    fprintf(stderr, "DIARIZE_SEGMENTATION_MODEL is not set\n");
    return 1;
  }

  const SherpaOnnxWave *wave = SherpaOnnxReadWave(argv[1]);
  if (!wave) {
    fprintf(stderr, "cannot read %s\n", argv[1]);
    return 1;
  }

  SherpaOnnxOfflineSpeakerDiarizationConfig config;
  memset(&config, 0, sizeof(config));
  config.segmentation.pyannote.model = segmentation_model;
  config.segmentation.num_threads = 1;
  config.segmentation.debug = 0;
  config.segmentation.provider = "cpu";
  config.embedding.model = embedding_model;
  config.embedding.num_threads = 1;
  config.embedding.debug = 0;
  config.embedding.provider = "cpu";
  config.clustering.num_clusters = -1;
  config.clustering.threshold = (float)atof(env_or("DIARIZE_THRESHOLD", "0.5"));
  config.min_duration_on = 0.3f;
  config.min_duration_off = 0.5f;

  const SherpaOnnxOfflineSpeakerDiarization *sd =
      SherpaOnnxCreateOfflineSpeakerDiarization(&config);
  if (!sd) {
    fprintf(stderr, "cannot create the diarizer (segmentation=%s embedding=%s)\n",
            segmentation_model, embedding_model);
    SherpaOnnxFreeWave(wave);
    return 1;
  }

  const SherpaOnnxOfflineSpeakerDiarizationResult *result =
      SherpaOnnxOfflineSpeakerDiarizationProcess(sd, wave->samples, wave->num_samples);
  if (!result) {
    fprintf(stderr, "diarization failed\n");
    SherpaOnnxDestroyOfflineSpeakerDiarization(sd);
    SherpaOnnxFreeWave(wave);
    return 1;
  }
  int32_t num_segments = SherpaOnnxOfflineSpeakerDiarizationResultGetNumSegments(result);
  int32_t num_speakers = SherpaOnnxOfflineSpeakerDiarizationResultGetNumSpeakers(result);
  const SherpaOnnxOfflineSpeakerDiarizationSegment *segments =
      SherpaOnnxOfflineSpeakerDiarizationResultSortByStartTime(result);

  SherpaOnnxSpeakerEmbeddingExtractorConfig embedding_config;
  memset(&embedding_config, 0, sizeof(embedding_config));
  embedding_config.model = embedding_model;
  embedding_config.num_threads = 1;
  embedding_config.debug = 0;
  embedding_config.provider = "cpu";
  const SherpaOnnxSpeakerEmbeddingExtractor *extractor =
      SherpaOnnxCreateSpeakerEmbeddingExtractor(&embedding_config);
  if (!extractor) {
    fprintf(stderr, "cannot load speaker embedding model %s\n", embedding_model);
    SherpaOnnxOfflineSpeakerDiarizationDestroyResult(result);
    SherpaOnnxDestroyOfflineSpeakerDiarization(sd);
    SherpaOnnxFreeWave(wave);
    return 1;
  }
  int32_t dim = SherpaOnnxSpeakerEmbeddingExtractorDim(extractor);

  printf("{\"speakers\": %d, \"segments\": [", num_speakers);
  int printed = 0;
  for (int32_t i = 0; i < num_segments; i++) {
    int32_t from = (int32_t)(segments[i].start * wave->sample_rate);
    int32_t to = (int32_t)(segments[i].end * wave->sample_rate);
    if (from < 0) {
      from = 0;
    }
    if (to > wave->num_samples) {
      to = wave->num_samples;
    }
    if (to <= from) {
      continue;
    }

    const SherpaOnnxOnlineStream *stream =
        SherpaOnnxSpeakerEmbeddingExtractorCreateStream(extractor);
    SherpaOnnxOnlineStreamAcceptWaveform(stream, wave->sample_rate,
                                         wave->samples + from, to - from);
    SherpaOnnxOnlineStreamInputFinished(stream);
    if (!SherpaOnnxSpeakerEmbeddingExtractorIsReady(extractor, stream)) {
      SherpaOnnxDestroyOnlineStream(stream);
      continue;
    }
    const float *vector = SherpaOnnxSpeakerEmbeddingExtractorComputeEmbedding(extractor, stream);

    if (printed > 0) {
      printf(", ");
    }
    printf("{\"start\": %.3f, \"end\": %.3f, \"speaker\": %d, \"vector\": [",
           segments[i].start, segments[i].end, segments[i].speaker);
    for (int32_t j = 0; j < dim; j++) {
      if (j > 0) {
        printf(", ");
      }
      printf("%.9g", vector[j]);
    }
    printf("]}");
    printed++;

    SherpaOnnxSpeakerEmbeddingExtractorDestroyEmbedding(vector);
    SherpaOnnxDestroyOnlineStream(stream);
  }
  printf("]}\n");

  SherpaOnnxDestroySpeakerEmbeddingExtractor(extractor);
  SherpaOnnxOfflineSpeakerDiarizationDestroySegment(segments);
  SherpaOnnxOfflineSpeakerDiarizationDestroyResult(result);
  SherpaOnnxDestroyOfflineSpeakerDiarization(sd);
  SherpaOnnxFreeWave(wave);
  return 0;
}
