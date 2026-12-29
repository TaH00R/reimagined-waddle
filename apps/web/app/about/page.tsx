import type { Metadata } from "next";

export const metadata: Metadata = { title: "Sources and limits" };

export default function About() {
  return (
    <article className="wide prose">
      <h1>Sources and limits</h1>
      <h2>What is in the atlas</h2>
      <p>
        A sample of aquatic animals, not a complete list. Within each group, species with wide Wikipedia coverage come first, and each needs at
        least one openly licensed photo. That favours familiar animals. Birds are left out. Most species come from the sea, because the main
        taxonomic source is a register of marine species.
      </p>
      <h2>Where the facts come from</h2>
      <ul>
        <li>Names, classification, body sizes, Red List categories and water type: <a href="https://www.marinespecies.org">WoRMS</a>, CC BY 4.0. Red List categories are as WoRMS records them and may lag behind the IUCN.</li>
        <li>Freshwater species that WoRMS leaves out: <a href="https://www.gbif.org/dataset/d7dddbf4-2cf0-4f39-9b2a-bb099caae36c">GBIF Backbone Taxonomy</a>, CC BY 4.0. It says a species lives in fresh water, but not that it is absent from the sea.</li>
        <li>Locations and depths: <a href="https://obis.org">OBIS</a> and <a href="https://www.gbif.org">GBIF</a>, only from datasets released under CC0 or CC BY.</li>
        <li>Photos: <a href="https://commons.wikimedia.org">Wikimedia Commons</a>, only under CC0, public domain, CC BY or CC BY-SA.</li>
        <li>Descriptions: English Wikipedia, CC BY-SA 4.0.</li>
        <li>Links between these sources: <a href="https://www.wikidata.org">Wikidata</a>, CC0.</li>
      </ul>
      <p>When a source says nothing, the page says “Unknown”. When sources disagree, all their values are shown.</p>
      <h2>What the 3D models are</h2>
      <p>
        Models marked “AI reconstruction” come from TripoSR, a general image-to-3D model that was not trained for animals. It sees one photo and
        invents everything the photo doesn’t show. Fins, limbs and body thickness can be wrong or missing. No biologist has checked them. They
        have no real-world scale. Do not use them to identify a species or study its anatomy.
      </p>
      <p>A model made from a share-alike photo is offered under that photo’s licence.</p>
      <h2>The dive</h2>
      <p>
        On the home page, each animal sits at the median depth of its sampled OBIS records, and needs at least five. For animals that dive or
        travel, that is only a middle point. Photos had their backgrounds removed and were tinted. A few old drawings are marked “illustration”.
      </p>
      <h2>Maps</h2>
      <p>Dots are single documented records, rounded to a tenth of a degree. Gaps usually mean nobody has looked, or that the data isn’t openly licensed.</p>
      <h2>Remove something</h2>
      <p>If you hold rights to an image here, contact the site’s operator. Withdrawing an image also deletes every model made from it.</p>
    </article>
  );
}
