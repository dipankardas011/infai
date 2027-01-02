import { dataURL } from "../../lib/dom";
import type { Artifact, ChatImage, MemoryRecall } from "../../lib/types";
import { Icon } from "../../ui/Icon";
import { Thumbs } from "../../ui/Thumbs";
import styles from "./Attached.module.css";

// Only raster types: anything else is offered as nothing rather than rendered.
const raster = /^image\/(png|jpeg|webp|gif)$/;

export function Images({ images }: { images: ChatImage[] }) {
  return (
    <Thumbs className={styles.attached}>
      {images
        .filter((i) => raster.test(i.media_type))
        .map((image, i) => (
          <img key={i} src={dataURL(image)} alt={image.name || `attached image ${i + 1}`} />
        ))}
    </Thumbs>
  );
}

export function Artifacts({ artifacts }: { artifacts: Artifact[] }) {
  return (
    <Thumbs artifacts>
      {artifacts
        .filter((a) => raster.test(a.media_type) && a.data)
        .map((artifact, i) => (
          <figure key={i}>
            <img src={dataURL(artifact)} alt={artifact.prompt || `generated image ${i + 1}`} />
            <figcaption>
              {artifact.prompt}{" "}
              <a href={dataURL(artifact)} download={`generated-image-${i + 1}.${artifact.media_type.slice(6)}`}>
                Save image {i + 1}
              </a>
            </figcaption>
          </figure>
        ))}
    </Thumbs>
  );
}

export function Recall({ recall }: { recall: MemoryRecall }) {
  const count = recall.memories.length;
  return (
    <details className={styles.recall}>
      <summary>
        <Icon name="brain" /> harness added {count} {count === 1 ? "memory" : "memories"}
        {!!recall.more && ` · ${recall.more} more left out`}
      </summary>
      {recall.memories.map((m) => (
        <div key={m.id}>
          <b>{m.title}</b>{" "}
          <small>
            {m.scope} ·{" "}
            {m.generalized_by
              ? `general rule of ${recall.memories.find((n) => n.id === m.generalized_by)?.title ?? "another memory"}`
              : (m.matched ?? []).join(", ")}
          </small>
          <p>{m.description}</p>
          <p>
            <Icon name="nested" /> {m.condition}
          </p>
          {m.exception && <p>! {m.exception}</p>}
        </div>
      ))}
    </details>
  );
}
